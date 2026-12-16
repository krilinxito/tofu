package main

import (
	"os"
	"testing"
)

func TestParseAgyModels(t *testing.T) {
	b, err := os.ReadFile("../../../docs/samples/agy/models.txt")
	if err != nil {
		t.Fatal(err)
	}
	ms := parseAgyModels(string(b))
	if len(ms) < 5 || ms[0].ID == "" || ms[0].Name == "" {
		t.Fatalf("%+v", ms)
	}
	if got := parseAgyModels("Fetching available models...\nbad line\nx y\tName\nok\tOK\n"); len(got) != 1 || got[0].ID != "ok" {
		t.Fatalf("%+v", got)
	}
}
