package notify

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"
)

type memSettings map[string]string

func (m memSettings) Setting(_ context.Context, k string) (string, error) { return m[k], nil }
func (m memSettings) PutSetting(_ context.Context, k, v string) error {
	m[k] = v
	return nil
}

func TestVAPIDPersistenceAndSigning(t *testing.T) {
	st := memSettings{}
	v1, err := LoadOrCreateVAPID(context.Background(), st, "https://pc.tail.ts.net")
	if err != nil {
		t.Fatal(err)
	}
	v2, err := LoadOrCreateVAPID(context.Background(), st, "https://pc.tail.ts.net")
	if err != nil {
		t.Fatal(err)
	}
	if v1.PublicKey != v2.PublicKey || len(v1.PublicKey) != 87 { // 65 bytes base64url = 87 chars
		t.Fatalf("public key mismatch or bad length: %q vs %q", v1.PublicKey, v2.PublicKey)
	}

	hdr, err := v1.Header("https://fcm.googleapis.com/fcm/send/abc123", time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hdr, "vapid t=") || !strings.Contains(hdr, ", k="+v1.PublicKey) {
		t.Fatalf("unexpected header: %s", hdr)
	}
	jwtPart := strings.TrimPrefix(strings.Split(hdr, ",")[0], "vapid t=")
	parts := strings.Split(jwtPart, ".")
	if len(parts) != 3 {
		t.Fatalf("bad jwt: %s", jwtPart)
	}
	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		t.Fatal(err)
	}
	if claims["aud"] != "https://fcm.googleapis.com" {
		t.Fatalf("bad aud: %+v", claims)
	}
	// Verify ES256 signature against the public key.
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		t.Fatalf("bad sig: %v len=%d", err, len(sig))
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(&v1.Private.PublicKey, digest[:], r, s) {
		t.Fatal("VAPID JWT signature failed verification")
	}
}
