package notify

// Notifications for the Tofu app on a phone (Phase 10, ADR 0014). The phone
// registers with UnifiedPush (the ntfy app delivers in the background) and
// gives each daemon its endpoint and keys. What goes there is encrypted for
// the phone (RFC 8291, aes128gcm), so the push server only sees noise.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrGone is a push endpoint that no longer exists: the phone unregistered or
// the app was removed. It should be forgotten.
var ErrGone = errors.New("the phone is no longer registered there")

// maxPush is the most a push message may carry before encryption.
const maxPush = 3993

// Phone is a phone's push subscription, as the Tofu app reports it.
type Phone struct {
	Endpoint string `json:"endpoint"`
	Key      string `json:"key"`  // P-256 public key, uncompressed, base64url
	Auth     string `json:"auth"` // 16 bytes, base64url
	// Device is how the phone knows this daemon, so a tap opens the session.
	Device string `json:"device"`
	Name   string `json:"name,omitempty"`
	// Paired is the paired device that registered it (ADR 0019); set by the
	// daemon, never by the client.
	Paired string `json:"-"`
}

// Check tells whether a subscription can be used.
func (p Phone) Check() error {
	u, err := url.Parse(p.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(p.Endpoint) > 1024 {
		return errors.New("the endpoint must be an https address")
	}
	if _, err := p.keys(); err != nil {
		return err
	}
	if len(p.Device) > 512 || len(p.Name) > 100 {
		return errors.New("name too long")
	}
	return nil
}

type phoneKeys struct {
	pub  *ecdh.PublicKey
	auth []byte
}

func (p Phone) keys() (phoneKeys, error) {
	k, err1 := b64(p.Key)
	a, err2 := b64(p.Auth)
	if err1 != nil || err2 != nil || len(a) != 16 {
		return phoneKeys{}, errors.New("bad push keys")
	}
	pub, err := ecdh.P256().NewPublicKey(k)
	if err != nil {
		return phoneKeys{}, errors.New("bad push keys")
	}
	return phoneKeys{pub, a}, nil
}

// b64 reads base64 with or without padding, url or standard alphabet.
func b64(s string) ([]byte, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	s = strings.NewReplacer("+", "-", "/", "_").Replace(s)
	return base64.RawURLEncoding.DecodeString(s)
}

// PushNote is what the app on the phone reads.
type PushNote struct {
	V       int    `json:"v"`
	Seq     string `json:"seq"`
	Kind    string `json:"kind,omitempty"` // picks the cat's face
	Title   string `json:"title,omitempty"`
	Body    string `json:"body,omitempty"`
	Urgent  bool   `json:"urgent,omitempty"`
	Device  string `json:"device,omitempty"`
	Session string `json:"session,omitempty"`
	Clear   bool   `json:"clear,omitempty"`
}

// encrypt makes an aes128gcm body for one phone (RFC 8291 §3, RFC 8188).
func encrypt(k phoneKeys, plain []byte) ([]byte, error) {
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return seal(k, as, salt, plain)
}

func seal(k phoneKeys, as *ecdh.PrivateKey, salt, plain []byte) ([]byte, error) {
	shared, err := as.ECDH(k.pub)
	if err != nil {
		return nil, err
	}
	asPub, uaPub := as.PublicKey().Bytes(), k.pub.Bytes()
	info := append(append([]byte("WebPush: info\x00"), uaPub...), asPub...)
	prkKey, err := hkdf.Extract(sha256.New, shared, k.auth)
	if err != nil {
		return nil, err
	}
	ikm, err := hkdf.Expand(sha256.New, prkKey, string(info), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.Write(salt)
	binary.Write(&out, binary.BigEndian, uint32(4096))
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	// One record: the text and its delimiter (2 = last record), no padding.
	return gcm.Seal(out.Bytes(), nonce, append(plain, 2), nil), nil
}

// sendPush encrypts a note for a phone and posts it to its endpoint.
func sendPush(ctx context.Context, p Phone, n PushNote) error {
	return sendPushWithVAPID(ctx, p, n, nil)
}

func sendPushWithVAPID(ctx context.Context, p Phone, n PushNote, v *VAPID) error {
	k, err := p.keys()
	if err != nil {
		return err
	}
	n.V = 1
	plain, err := json.Marshal(n)
	if err != nil {
		return err
	}
	if len(plain) > maxPush {
		n.Body = ""
		plain, _ = json.Marshal(n)
	}
	body, err := encrypt(k, plain)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "tofu")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	if n.Urgent {
		req.Header.Set("Urgency", "high")
	}
	if v != nil {
		if authHdr, err := v.Header(p.Endpoint, time.Now()); err == nil {
			req.Header.Set("Authorization", authHdr)
		}
	}
	res, err := client.Do(req)
	if err != nil {
		if ue, ok := err.(*url.Error); ok {
			err = ue.Err // the endpoint is a secret, like a topic
		}
		return fmt.Errorf("can't reach the phone's push server: %w", err)
	}
	res.Body.Close()
	switch {
	case res.StatusCode/100 == 2:
		return nil
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	}
	return fmt.Errorf("the phone's push server answered %d", res.StatusCode)
}
