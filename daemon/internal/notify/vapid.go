package notify

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"time"
)

// VAPID holds a daemon's P-256 keypair for standard browser Web Push (RFC 8292,
// ADR 0031), enabling vanilla PWA push notifications on Android Chrome & iOS
// Safari without ntfy or a native APK.
type VAPID struct {
	Private     *ecdsa.PrivateKey
	PublicKey   string        // uncompressed 65-byte P-256 point, base64url (no padding)
	Subject     string        // mailto: or https:// URI (RFC 8292; must be valid public URL/email for Apple APNs)
	SubjectFunc func() string // optional live lookup (e.g. Tailscale URL once connected)
}

type settingStore interface {
	Setting(ctx context.Context, key string) (string, error)
	PutSetting(ctx context.Context, key, value string) error
}

const (
	vapidSettingKey     = "vapid_private_key"
	defaultVAPIDSubject = "https://github.com/krilinxito/tofu"
)

// LoadOrCreateVAPID loads the persisted VAPID keypair from SQLite settings or
// generates and saves a new P-256 keypair on first run.
func LoadOrCreateVAPID(ctx context.Context, st settingStore, subject string) (*VAPID, error) {
	if subject == "" {
		subject = defaultVAPIDSubject
	}
	var priv *ecdsa.PrivateKey
	raw, err := st.Setting(ctx, vapidSettingKey)
	if err != nil {
		return nil, err
	}
	if raw != "" {
		priv, err = decodeVAPIDPrivate(raw)
		if err != nil {
			return nil, fmt.Errorf("decode stored vapid key: %w", err)
		}
	} else {
		priv, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		if err := st.PutSetting(ctx, vapidSettingKey, encodeVAPIDPrivate(priv)); err != nil {
			return nil, err
		}
	}
	return &VAPID{
		Private:   priv,
		PublicKey: encodeVAPIDPublic(&priv.PublicKey),
		Subject:   subject,
	}, nil
}

func encodeVAPIDPrivate(k *ecdsa.PrivateKey) string {
	d := make([]byte, 32)
	k.D.FillBytes(d)
	return base64.RawURLEncoding.EncodeToString(d)
}

func decodeVAPIDPrivate(s string) (*ecdsa.PrivateKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != 32 {
		return nil, errors.New("invalid P-256 scalar")
	}
	curve := elliptic.P256()
	d := new(big.Int).SetBytes(b)
	x, y := curve.ScalarBaseMult(b)
	return &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: curve, X: x, Y: y}, D: d}, nil
}

func encodeVAPIDPublic(pub *ecdsa.PublicKey) string {
	b := make([]byte, 65)
	b[0] = 0x04
	pub.X.FillBytes(b[1:33])
	pub.Y.FillBytes(b[33:65])
	return base64.RawURLEncoding.EncodeToString(b)
}

// Header returns the RFC 8292 `Authorization` header value (`vapid t=..., k=...`)
// signed for the given push endpoint origin.
func (v *VAPID) Header(endpoint string, now time.Time) (string, error) {
	if v == nil || v.Private == nil {
		return "", errors.New("missing vapid key")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("invalid push endpoint")
	}
	aud := u.Scheme + "://" + u.Host
	sub := v.Subject
	if v.SubjectFunc != nil {
		if live := strings.TrimSpace(v.SubjectFunc()); live != "" {
			sub = live
		}
	}
	if sub == "" || strings.HasSuffix(strings.ToLower(sub), "@localhost") {
		sub = defaultVAPIDSubject
	}
	head, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "ES256"})
	claims, _ := json.Marshal(map[string]any{
		"aud": aud,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": sub,
	})
	signingInput := base64.RawURLEncoding.EncodeToString(head) + "." + base64.RawURLEncoding.EncodeToString(claims)
	hash := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, v.Private, hash[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	jwt := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
	return fmt.Sprintf("vapid t=%s, k=%s", jwt, v.PublicKey), nil
}
