package notify

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The example in RFC 8291, Appendix A.
func TestSealRFC8291(t *testing.T) {
	d := func(s string) []byte {
		b, err := b64(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	as, err := ecdh.P256().NewPrivateKey(d("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	p := Phone{Key: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", Auth: "BTBZMqHH6r4Tts7J_aSIgg"}
	k, err := p.keys()
	if err != nil {
		t.Fatal(err)
	}
	got, err := seal(k, as, d("DGv6ra1nlYgDCS1FRnbzlw"), []byte("When I grow up, I want to be a watermelon"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if s := base64.RawURLEncoding.EncodeToString(got); s != want {
		t.Fatalf("got  %s\nwant %s", s, want)
	}
}

func TestPhoneCheck(t *testing.T) {
	ok := Phone{Endpoint: "https://ntfy.sh/upAbC?up=1", Key: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", Auth: "BTBZMqHH6r4Tts7J_aSIgg=="}
	if err := ok.Check(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Phone{
		{Endpoint: "http://ntfy.sh/up", Key: ok.Key, Auth: ok.Auth},
		{Endpoint: "file:///etc/passwd", Key: ok.Key, Auth: ok.Auth},
		{Endpoint: ok.Endpoint, Key: "AAAA", Auth: ok.Auth},
		{Endpoint: ok.Endpoint, Key: ok.Key, Auth: "AAAA"},
	} {
		if p.Check() == nil {
			t.Errorf("accepted %+v", p)
		}
	}
}

func TestSendPush(t *testing.T) {
	var got http.Header
	var n int
	gone := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header
		b, _ := io.ReadAll(r.Body)
		n = len(b)
		if gone {
			w.WriteHeader(http.StatusGone)
		}
	}))
	defer srv.Close()
	old := client
	client = srv.Client()
	defer func() { client = old }()
	p := Phone{Endpoint: srv.URL + "/up", Key: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", Auth: "BTBZMqHH6r4Tts7J_aSIgg"}
	if err := sendPush(context.Background(), p, PushNote{Seq: "x", Title: "Claude Code needs you", Urgent: true}); err != nil {
		t.Fatal(err)
	}
	if got.Get("Content-Encoding") != "aes128gcm" || got.Get("Urgency") != "high" || got.Get("TTL") == "" || n < 86+16 {
		t.Fatalf("headers %v, %d bytes", got, n)
	}
	gone = true
	if err := sendPush(context.Background(), p, PushNote{Seq: "x", Clear: true}); err != ErrGone {
		t.Fatalf("gone: %v", err)
	}
}
