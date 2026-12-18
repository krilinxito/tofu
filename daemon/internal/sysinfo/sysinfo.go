// Package sysinfo samples host system resources (CPU, RAM, NVIDIA GPUs, MACs)
// and sends Wake-on-LAN magic packets.
package sysinfo

import (
	"context"
	"encoding/hex"
	"fmt"
	"math"
	"net"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

const defaultCacheTTL = 5 * time.Second

// GPU holds utilization and memory statistics for a single GPU.
type GPU struct {
	Name       string  `json:"name"`
	UtilPct    float64 `json:"util_pct"`
	MemUsedMB  uint64  `json:"mem_used_mb"`
	MemTotalMB uint64  `json:"mem_total_mb"`
}

// Resources is a point-in-time snapshot of host CPU, RAM, GPUs, and MACs.
type Resources struct {
	CPUPct     float64  `json:"cpu_pct"`
	RAMUsedMB  uint64   `json:"ram_used_mb"`
	RAMTotalMB uint64   `json:"ram_total_mb"`
	GPUs       []GPU    `json:"gpus"`
	MACs       []string `json:"macs"`
	UpdatedAt  int64    `json:"updated_at"`
}

// Sampler caches host resource snapshots for a short TTL (5 seconds).
type Sampler struct {
	mu        sync.Mutex
	ttl       time.Duration
	now       func() time.Time
	cached    Resources
	cachedAt  time.Time
	haveCache bool
	cpu       cpuState

	// Overridable hooks for deterministic tests.
	queryGPU  func(ctx context.Context) []GPU
	queryMACs func() []string
}

// NewSampler creates a Sampler with the default 5-second cache TTL.
func NewSampler() *Sampler {
	return &Sampler{
		ttl: defaultCacheTTL,
		now: time.Now,
	}
}

// Snapshot returns host resources, reusing the cached reading within the TTL.
func (s *Sampler) Snapshot(ctx context.Context) Resources {
	s.mu.Lock()
	defer s.mu.Unlock()

	nowFn := s.now
	if nowFn == nil {
		nowFn = time.Now
	}
	ttl := s.ttl
	if ttl <= 0 {
		ttl = defaultCacheTTL
	}

	now := nowFn()
	if s.haveCache && now.Sub(s.cachedAt) < ttl {
		return cloneResources(s.cached)
	}

	cpuPct, ramUsedMB, ramTotalMB := s.cpu.sample()
	if math.IsNaN(cpuPct) || math.IsInf(cpuPct, 0) || cpuPct < 0 {
		cpuPct = 0
	} else if cpuPct > 100 {
		cpuPct = 100
	}
	cpuPct = math.Round(cpuPct*10) / 10

	gpuFn := s.queryGPU
	if gpuFn == nil {
		gpuFn = sampleNvidiaGPUs
	}
	gpus := gpuFn(ctx)
	if gpus == nil {
		gpus = []GPU{}
	}

	macFn := s.queryMACs
	if macFn == nil {
		macFn = listMACs
	}
	macs := macFn()
	if macs == nil {
		macs = []string{}
	}

	res := Resources{
		CPUPct:     cpuPct,
		RAMUsedMB:  ramUsedMB,
		RAMTotalMB: ramTotalMB,
		GPUs:       gpus,
		MACs:       macs,
		UpdatedAt:  now.Unix(),
	}
	s.cached = res
	s.cachedAt = now
	s.haveCache = true
	return cloneResources(res)
}

func cloneResources(r Resources) Resources {
	gpus := make([]GPU, len(r.GPUs))
	copy(gpus, r.GPUs)
	macs := make([]string, len(r.MACs))
	copy(macs, r.MACs)
	r.GPUs = gpus
	r.MACs = macs
	return r
}

func sampleNvidiaGPUs(ctx context.Context) []GPU {
	if _, err := exec.LookPath("nvidia-smi"); err != nil {
		return []GPU{}
	}
	qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		qctx,
		"nvidia-smi",
		"--query-gpu=name,utilization.gpu,memory.used,memory.total",
		"--format=csv,noheader,nounits",
	)
	out, err := cmd.Output()
	if err != nil {
		return []GPU{}
	}
	return parseNvidiaSMI(string(out))
}

// parseNvidiaSMI loosely parses CSV output from nvidia-smi without failing on
// missing, N/A, or unexpected fields.
func parseNvidiaSMI(out string) []GPU {
	gpus := []GPU{}
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 4 {
			continue
		}
		n := len(parts)
		name := strings.TrimSpace(strings.Join(parts[:n-3], ","))
		if name == "" {
			continue
		}
		util := parseLooseFloat(parts[n-3])
		if util < 0 {
			util = 0
		} else if util > 100 {
			util = 100
		}
		memUsed := parseLooseUint64(parts[n-2])
		memTotal := parseLooseUint64(parts[n-1])
		gpus = append(gpus, GPU{
			Name:       name,
			UtilPct:    util,
			MemUsedMB:  memUsed,
			MemTotalMB: memTotal,
		})
	}
	return gpus
}

func parseLooseFloat(s string) float64 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "%")
	s = strings.TrimSuffix(s, "MiB")
	s = strings.TrimSpace(s)
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return v
}

func parseLooseUint64(s string) uint64 {
	v := parseLooseFloat(s)
	if v <= 0 {
		return 0
	}
	return uint64(math.Round(v))
}

func listMACs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{}
	}
	seen := map[string]bool{}
	macs := []string{}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if len(iface.HardwareAddr) != 6 {
			continue
		}
		allZero := true
		for _, b := range iface.HardwareAddr {
			if b != 0 {
				allZero = false
				break
			}
		}
		if allZero {
			continue
		}
		addr := strings.ToLower(iface.HardwareAddr.String())
		if !seen[addr] {
			seen[addr] = true
			macs = append(macs, addr)
		}
	}
	sort.Strings(macs)
	return macs
}

// parseMAC validates a standard 6-octet MAC address separated by ':' or '-'.
func parseMAC(mac string) ([6]byte, error) {
	var out [6]byte
	mac = strings.TrimSpace(mac)
	if len(mac) != 17 {
		return out, fmt.Errorf("%w: invalid MAC address %q", errs.BadRequest, mac)
	}
	sep := mac[2]
	if sep != ':' && sep != '-' {
		return out, fmt.Errorf("%w: invalid MAC address %q", errs.BadRequest, mac)
	}
	parts := strings.Split(mac, string(sep))
	if len(parts) != 6 {
		return out, fmt.Errorf("%w: invalid MAC address %q", errs.BadRequest, mac)
	}
	for i, p := range parts {
		if len(p) != 2 {
			return out, fmt.Errorf("%w: invalid MAC address %q", errs.BadRequest, mac)
		}
		b, err := hex.DecodeString(p)
		if err != nil || len(b) != 1 {
			return out, fmt.Errorf("%w: invalid MAC address %q", errs.BadRequest, mac)
		}
		out[i] = b[0]
	}
	return out, nil
}

// buildMagicPacket builds the standard 102-byte Wake-on-LAN magic packet:
// six 0xFF bytes followed by 16 repetitions of the 6-byte MAC address.
func buildMagicPacket(mac [6]byte) [102]byte {
	var pkt [102]byte
	for i := 0; i < 6; i++ {
		pkt[i] = 0xff
	}
	for i := 0; i < 16; i++ {
		copy(pkt[6+i*6:], mac[:])
	}
	return pkt
}

// SendWOL validates mac (aa:bb:cc:dd:ee:ff or aa-bb-cc-dd-ee-ff) and broadcasts
// a 102-byte Wake-on-LAN magic packet to UDP 255.255.255.255:9.
func SendWOL(mac string) error {
	hw, err := parseMAC(mac)
	if err != nil {
		return err
	}
	pkt := buildMagicPacket(hw)
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{
		IP:   net.IPv4bcast,
		Port: 9,
	})
	if err != nil {
		return fmt.Errorf("wol dial: %w", err)
	}
	defer conn.Close()
	if _, err := conn.Write(pkt[:]); err != nil {
		return fmt.Errorf("wol send: %w", err)
	}
	return nil
}
