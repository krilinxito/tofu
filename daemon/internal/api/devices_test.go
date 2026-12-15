package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/paired"
)

// A valid P-256 public key, as the phone sends it (RFC 8291 test vector).
const testPhoneKey = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"

// The headers `tailscale serve` adds for the owner.
var fromOwner = map[string]string{"Tailscale-User-Login": "me@example.com", "X-Forwarded-For": "100.64.0.9"}

func with(h map[string]string, kv ...string) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

// newCode asks for a pairing code with this computer's token.
func (e *env) newCode(t *testing.T) string {
	t.Helper()
	var c struct {
		Code    string
		Expires int64
	}
	if code := e.do(t, "POST", "/pair/codes", nil, &c); code != 201 || len(c.Code) != 32 {
		t.Fatal(code, c)
	}
	return c.Code
}

func (e *env) redeemCode(t *testing.T, code, name string, hdr map[string]string) (int, string) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"code": code, "name": name})
	res, body := e.raw(t, "POST", "/api/v1/pair/redeem", string(b), with(hdr, "Content-Type", "application/json"))
	var out struct{ Token string }
	json.Unmarshal([]byte(body), &out)
	if res.StatusCode == 201 && res.Header.Get("Cache-Control") != "no-store" {
		t.Error("the token answer may be cached")
	}
	return res.StatusCode, out.Token
}

// pairDevice pairs a device the way the owner's phone does, through serve.
func (e *env) pairDevice(t *testing.T, name string) string {
	t.Helper()
	code, tok := e.redeemCode(t, e.newCode(t), name, fromOwner)
	if code != 201 || len(tok) != 64 {
		t.Fatal("pairing:", code)
	}
	return tok
}

func (e *env) get(t *testing.T, path, token string, hdr map[string]string) int {
	t.Helper()
	res, _ := e.raw(t, "GET", "/api/v1"+path, "", with(hdr, "Authorization", "Bearer "+token))
	return res.StatusCode
}

func TestPairingCodes(t *testing.T) {
	e := newEnv(t)
	code := e.newCode(t)
	// Only the owner may redeem from afar.
	for name, h := range map[string]map[string]string{
		"another user":  {"Tailscale-User-Login": "eve@example.com", "X-Forwarded-For": "100.64.0.9"},
		"no identity":   {"X-Forwarded-For": "100.64.0.9"},
		"funnel":        {"Tailscale-Funnel-Request": "?1"},
		"with no owner": with(fromOwner, "Tailscale-User-Login", "nobody@example.com"),
	} {
		if c, _ := e.redeemCode(t, code, "x", h); c != 403 {
			t.Errorf("%s: %d", name, c)
		}
	}
	// None of those touched the code.
	c, tok := e.redeemCode(t, code, "Redmi Note 8", fromOwner)
	if c != 201 {
		t.Fatal(c)
	}
	if e.get(t, "/sessions", tok, fromOwner) != 200 {
		t.Fatal("the new token doesn't work from afar")
	}
	if c, _ := e.redeemCode(t, code, "again", fromOwner); c != 403 {
		t.Fatal("a used code worked:", c)
	}
	// From this computer, without Tailscale, works too.
	if c, _ := e.redeemCode(t, e.newCode(t), "browser", nil); c != 201 {
		t.Fatal("local:", c)
	}
	// Expired.
	old := e.newCode(t)
	now := time.Now().Add(paired.CodeTTL)
	e.api.Paired.Now = func() time.Time { return now }
	if c, _ := e.redeemCode(t, old, "late", fromOwner); c != 403 {
		t.Fatal("an expired code worked:", c)
	}
}

func TestPairingIsRateLimited(t *testing.T) {
	e := newEnv(t)
	good := e.newCode(t)
	var c int
	for i := 0; i < 20 && c != 429; i++ {
		c, _ = e.redeemCode(t, strings.Repeat("ab", 16), "guess", fromOwner)
	}
	if c != 429 {
		t.Fatal("no limit on wrong codes")
	}
	if c, _ := e.redeemCode(t, good, "me", nil); c != 429 {
		t.Fatal("the limit is per address:", c)
	}
	if c, _ := e.redeemCode(t, good, "me", fromOwner); c != 429 {
		t.Fatal("still trying codes:", c)
	}
}

// Another site's page can't try codes, so it can't use up the attempts.
func TestRedeemRefusesOtherSites(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 15; i++ {
		res, _ := e.raw(t, "POST", "/api/v1/pair/redeem", `{"code":"00000000000000000000000000000000"}`,
			map[string]string{"Origin": "https://evil.example", "Content-Type": "text/plain"})
		if res.StatusCode != 403 || res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Fatal(res.StatusCode)
		}
	}
	if c, _ := e.redeemCode(t, e.newCode(t), "me", nil); c != 201 {
		t.Fatal(c)
	}
}

func TestThisComputersTokenOnlyHere(t *testing.T) {
	e := newEnv(t)
	if e.get(t, "/sessions", e.token, nil) != 200 {
		t.Fatal("the CLI's token stopped working here")
	}
	res, body := e.raw(t, "GET", "/api/v1/sessions", "", with(fromOwner, "Authorization", "Bearer "+e.token))
	if res.StatusCode != 401 || !strings.Contains(body, `"pair_again"`) {
		t.Fatal(res.StatusCode, body)
	}
	if _, res, err := dialWS(e, "/events", e.token, fromOwner); err == nil || res.StatusCode != 401 {
		t.Fatal("events opened from afar with this computer's token")
	}
}

func dialWS(e *env, path, token string, hdr map[string]string) (*websocket.Conn, *http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h := http.Header{}
	for k, v := range hdr {
		h.Set(k, v)
	}
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.srv.URL, "http")+"/api/v1"+path,
		&websocket.DialOptions{Subprotocols: []string{auth.WSProtocol, auth.WSTokenPrefix + token}, HTTPHeader: h})
}

// Revoking one device ends its token, connections, file links and phone, and
// nothing of the others.
func TestRevokeOneDevice(t *testing.T) {
	e := newEnv(t)
	e.api.TokenRecheck = 50 * time.Millisecond
	_, at := e.project(t)
	a, b := e.pairDevice(t, "phone A"), e.pairDevice(t, "laptop B")

	type kit struct {
		events *websocket.Conn
		link   string
	}
	open := func(tok, endpoint string) kit {
		conn, _, err := dialWS(e, "/events", tok, fromOwner)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, _, err := conn.Read(ctx); err != nil { // the snapshot
			t.Fatal(err)
		}
		var l struct{ Path string }
		res, body := e.raw(t, "POST", "/api/v1"+at+"/file/link?path=a%20b.txt", "", with(fromOwner, "Authorization", "Bearer "+tok))
		if res.StatusCode != 201 || json.Unmarshal([]byte(body), &l) != nil {
			t.Fatal(res.StatusCode, body)
		}
		phone, _ := json.Marshal(map[string]string{"endpoint": endpoint, "key": testPhoneKey, "auth": "BTBZMqHH6r4Tts7J_aSIgg", "device": e.srv.URL})
		if res, body := e.raw(t, "POST", "/api/v1/phones", string(phone), with(fromOwner, "Authorization", "Bearer "+tok, "Content-Type", "application/json")); res.StatusCode != 200 {
			t.Fatal(res.StatusCode, body)
		}
		return kit{conn, l.Path}
	}
	ka := open(a, "https://push.example/a")
	kb := open(b, "https://push.example/b")

	var list struct {
		Devices []struct {
			ID, Name string
			Current  bool
		}
	}
	res, body := e.raw(t, "GET", "/api/v1/devices", "", with(fromOwner, "Authorization", "Bearer "+a))
	if json.Unmarshal([]byte(body), &list); res.StatusCode != 200 || len(list.Devices) != 2 || !list.Devices[0].Current || list.Devices[1].Current {
		t.Fatal(res.StatusCode, body)
	}
	if strings.Contains(body, "hash") || strings.Contains(body, a) {
		t.Fatal("the list gives tokens away:", body)
	}
	idA := list.Devices[0].ID

	// B revokes A.
	if res, _ := e.raw(t, "DELETE", "/api/v1/devices/"+idA, "", with(fromOwner, "Authorization", "Bearer "+b)); res.StatusCode != 204 {
		t.Fatal(res.StatusCode)
	}
	if e.get(t, "/sessions", a, fromOwner) != 401 {
		t.Fatal("A's token still works")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var err error
	for err == nil {
		_, _, err = ka.events.Read(ctx)
	}
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatal("A's events:", err)
	}
	if res, _ := e.raw(t, "GET", ka.link, "", fromOwner); res.StatusCode != 404 {
		t.Fatal("A's file link:", res.StatusCode)
	}
	for _, p := range e.api.Phones.List() {
		if p.Endpoint == "https://push.example/a" {
			t.Fatal("A's phone still gets notifications")
		}
	}

	// B is untouched.
	if e.get(t, "/sessions", b, fromOwner) != 200 {
		t.Fatal("B was cut off")
	}
	if res, _ := e.raw(t, "GET", kb.link, "", fromOwner); res.StatusCode != 200 {
		t.Fatal("B's link:", res.StatusCode)
	}
	if len(e.api.Phones.List()) != 1 {
		t.Fatal("B's phone was forgotten")
	}
	// B's stream stays open well past the recheck interval.
	closed := make(chan error, 1)
	go func() {
		for {
			if _, _, err := kb.events.Read(ctx); err != nil {
				closed <- err
				return
			}
		}
	}()
	select {
	case err := <-closed:
		t.Fatal("B's events closed:", err)
	case <-time.After(300 * time.Millisecond):
	}

	// B renames and then forgets itself.
	if res, _ := e.raw(t, "PATCH", "/api/v1/devices/self", `{"name":"Laptop"}`, with(fromOwner, "Authorization", "Bearer "+b)); res.StatusCode != 204 {
		t.Fatal(res.StatusCode)
	}
	if res, _ := e.raw(t, "DELETE", "/api/v1/devices/self", "", with(fromOwner, "Authorization", "Bearer "+b)); res.StatusCode != 204 {
		t.Fatal(res.StatusCode)
	}
	if e.get(t, "/sessions", b, fromOwner) != 401 {
		t.Fatal("B's token still works")
	}
	// This computer's own token isn't a device.
	if res, _ := e.raw(t, "DELETE", "/api/v1/devices/self", "", map[string]string{"Authorization": "Bearer " + e.token}); res.StatusCode != 400 {
		t.Fatal(res.StatusCode)
	}
}
