package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNtfyRequests(t *testing.T) {
	var got []string
	var body map[string]any
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		if r.Method == "POST" {
			body = nil
			json.NewDecoder(r.Body).Decode(&body)
		}
		if status == 302 {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		if status == 429 {
			w.Write([]byte(`{"code":42901,"http":429,"error":"limit reached"}`))
		}
	}))
	defer srv.Close()
	ctx, to := context.Background(), Target{srv.URL, "secret-topic"}
	m := Message{Title: "Claude Code needs you", Body: "añade · más", Priority: PriorityHigh, Tag: "key", Click: "https://pc.example/#/s/a/b", Seq: "q1"}
	if err := (Ntfy{}).Send(ctx, to, m); err != nil {
		t.Fatal(err)
	}
	if body["topic"] != "secret-topic" || body["title"] != m.Title || body["message"] != m.Body || body["priority"] != 4.0 ||
		body["click"] != m.Click || body["sequence_id"] != "q1" || body["tags"].([]any)[0] != "key" {
		t.Fatalf("%+v", body)
	}
	if err := (Ntfy{}).Clear(ctx, to, "q1"); err != nil {
		t.Fatal(err)
	}
	status = 429
	if err := (Ntfy{}).Send(ctx, to, m); err == nil || !strings.Contains(err.Error(), "429: limit reached") {
		t.Fatal(err)
	}
	status = 302
	if err := (Ntfy{}).Send(ctx, to, m); err == nil {
		t.Fatal("a redirect isn't a delivery")
	}
	if s := strings.Join(got, ","); s != "POST /,PUT /secret-topic/q1/clear,POST /,POST /" {
		t.Fatal(s)
	}
	srv.Close()
	if err := (Ntfy{}).Clear(ctx, to, "q1"); err == nil || strings.Contains(err.Error(), "secret-topic") {
		t.Fatal("errors are logged and must not contain the topic:", err)
	}
}
