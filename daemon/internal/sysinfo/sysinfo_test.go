package sysinfo

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

func TestNvidiaSMI(t *testing.T) {
	sample := `
NVIDIA GeForce RTX 4090, 37, 4120, 24564
NVIDIA GeForce RTX 3080, [N/A], 512.4, 10240
Tesla T4, 150, -5, 15360
broken line
, 10, 100, 200
`
	gpus := parseNvidiaSMI(sample)
	if len(gpus) != 3 {
		t.Fatalf("got %d gpus: %+v", len(gpus), gpus)
	}
	if gpus[0].Name != "NVIDIA GeForce RTX 4090" || gpus[0].UtilPct != 37 || gpus[0].MemUsedMB != 4120 || gpus[0].MemTotalMB != 24564 {
		t.Errorf("gpu[0] = %+v", gpus[0])
	}
	if gpus[1].Name != "NVIDIA GeForce RTX 3080" || gpus[1].UtilPct != 0 || gpus[1].MemUsedMB != 512 || gpus[1].MemTotalMB != 10240 {
		t.Errorf("gpu[1] = %+v", gpus[1])
	}
	if gpus[2].Name != "Tesla T4" || gpus[2].UtilPct != 100 || gpus[2].MemUsedMB != 0 || gpus[2].MemTotalMB != 15360 {
		t.Errorf("gpu[2] = %+v", gpus[2])
	}

	if empty := parseNvidiaSMI(""); empty == nil || len(empty) != 0 {
		t.Fatalf("empty output: %#v", empty)
	}
}

func TestWOLValidation(t *testing.T) {
	badMACs := []string{
		"",
		"aa:bb:cc:dd:ee",
		"aa:bb:cc:dd:ee:ff:00",
		"aa:bb-cc:dd:ee:ff",
		"aa:bb:cc:dd:ee:gg",
		"aabbccddeeff",
		"aa.bb.cc.dd.ee.ff",
		"123",
	}
	for _, mac := range badMACs {
		if err := SendWOL(mac); !errors.Is(err, errs.BadRequest) {
			t.Errorf("SendWOL(%q) = %v, want errs.BadRequest", mac, err)
		}
	}

	for _, good := range []string{"aa:bb:cc:dd:ee:ff", "AA-BB-CC-DD-EE-FF", "01:23:45:67:89:ab"} {
		hw, err := parseMAC(good)
		if err != nil {
			t.Fatalf("parseMAC(%q): %v", good, err)
		}
		pkt := buildMagicPacket(hw)
		if len(pkt) != 102 {
			t.Fatalf("packet length = %d, want 102", len(pkt))
		}
		for i := 0; i < 6; i++ {
			if pkt[i] != 0xff {
				t.Fatalf("header byte %d = %x, want ff", i, pkt[i])
			}
		}
		for rep := 0; rep < 16; rep++ {
			for b := 0; b < 6; b++ {
				if pkt[6+rep*6+b] != hw[b] {
					t.Fatalf("rep %d byte %d mismatch", rep, b)
				}
			}
		}
	}
}

func TestSysinfoSnapshot(t *testing.T) {
	now := time.Unix(1700000000, 0)
	gpuCalls := 0
	s := NewSampler()
	s.now = func() time.Time { return now }
	s.queryGPU = func(context.Context) []GPU {
		gpuCalls++
		return []GPU{{Name: "Mock GPU", UtilPct: 12, MemUsedMB: 256, MemTotalMB: 8192}}
	}

	r1 := s.Snapshot(context.Background())
	if r1.CPUPct < 0 || r1.CPUPct > 100 {
		t.Errorf("CPUPct out of range: %v", r1.CPUPct)
	}
	if r1.RAMTotalMB > 0 && r1.RAMUsedMB > r1.RAMTotalMB {
		t.Errorf("RAMUsedMB (%d) > RAMTotalMB (%d)", r1.RAMUsedMB, r1.RAMTotalMB)
	}
	if r1.GPUs == nil || len(r1.GPUs) != 1 || r1.MACs == nil {
		t.Errorf("unexpected slices: gpus=%#v macs=%#v", r1.GPUs, r1.MACs)
	}
	if r1.UpdatedAt != now.Unix() {
		t.Errorf("UpdatedAt = %d, want %d", r1.UpdatedAt, now.Unix())
	}

	// Mutating returned slices must not corrupt cached snapshot.
	r1.GPUs[0].Name = "Mutated"

	// Within 5s TTL, cache must be reused.
	now = now.Add(3 * time.Second)
	r2 := s.Snapshot(context.Background())
	if gpuCalls != 1 {
		t.Fatalf("expected 1 GPU call within TTL, got %d", gpuCalls)
	}
	if r2.GPUs[0].Name != "Mock GPU" {
		t.Fatalf("cached GPU was mutated: %+v", r2.GPUs[0])
	}
	if r2.UpdatedAt != 1700000000 {
		t.Errorf("cached UpdatedAt changed: %d", r2.UpdatedAt)
	}

	// Past 5s TTL, snapshot refreshes.
	now = now.Add(3 * time.Second)
	r3 := s.Snapshot(context.Background())
	if gpuCalls != 2 {
		t.Fatalf("expected 2 GPU calls after TTL, got %d", gpuCalls)
	}
	if r3.UpdatedAt != now.Unix() {
		t.Errorf("refreshed UpdatedAt = %d, want %d", r3.UpdatedAt, now.Unix())
	}
	if r3.CPUPct < 0 || r3.CPUPct > 100 {
		t.Errorf("refreshed CPUPct out of range: %v", r3.CPUPct)
	}
}
