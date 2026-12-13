package tailnet

import "testing"

// Shape of `tailscale status --json` (1.106), trimmed and scrubbed.
const sample = `{
  "Version": "1.106.4",
  "BackendState": "Running",
  "MagicDNSSuffix": "tail0000.ts.net",
  "Self": {"ID": "n1", "HostName": "pc", "DNSName": "pc.tail0000.ts.net.", "UserID": 123, "Online": true, "Unknown": [1,2]},
  "Peer": {"k": {"DNSName": "laptop.tail0000.ts.net.", "UserID": 123}},
  "User": {"123": {"ID": 123, "LoginName": "owner@example.com", "DisplayName": "Owner"},
           "456": {"ID": 456, "LoginName": "someone@example.com"}}
}`

func TestParse(t *testing.T) {
	s, ok := parse([]byte(sample))
	if !ok || s.DNSName != "pc.tail0000.ts.net" || s.Login != "owner@example.com" || !s.Online || s.URL() != "https://pc.tail0000.ts.net" {
		t.Fatalf("%+v %v", s, ok)
	}
	for _, bad := range []string{``, `{}`, `not json`, `{"Self":{}}`} {
		if _, ok := parse([]byte(bad)); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
	if (Self{}).URL() != "" {
		t.Fatal("empty URL")
	}
}
