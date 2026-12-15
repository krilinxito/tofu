package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/api"
)

func TestDefaultLine(t *testing.T) {
	for in, want := range map[string]string{
		`{"cost":{"total_cost_usd":0.126},"context_window":{"used_percentage":14}}`: "◆ tofu · $0.13 · 14%",
		`{"cost":{"total_usd":2},"context_window":{}}`:                              "◆ tofu · $2.00",
		`{}`: "◆ tofu", `nope`: "◆ tofu",
	} {
		if got := defaultLine([]byte(in)); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestDecodeChain(t *testing.T) {
	for in, want := range map[string]string{"b64:ZWNobyBoaQ": "echo hi", "echo hi": "echo hi", "b64:%%%": ""} {
		if got := decodeChain(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}

func TestForward(t *testing.T) {
	got := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- r.URL.Path + " " + r.Header.Get(api.HeaderAgent) + " " + string(b)
	}))
	defer srv.Close()
	t.Setenv("TOFU_AGENT_ID", "A1")
	t.Setenv("TOFU_API", srv.URL) // http://127.0.0.1:port
	forward(os.Getenv("TOFU_API"), "hook", "claude", []byte(`{}`), time.Now(), time.Second)
	if s := <-got; s != "/internal/hook/claude A1 {}" {
		t.Fatal(s)
	}
	// Payloads never go anywhere else.
	forward("http://localhost.evil.example:80", "hook", "claude", []byte(`{}`), time.Now(), time.Second)
	select {
	case s := <-got:
		t.Fatal(s)
	default:
	}
}
