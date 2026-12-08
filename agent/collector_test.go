package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIsCountedIface(t *testing.T) {
	for _, ignored := range []string{"lo", "lo0", "docker0", "veth1234", "wg0", "tun0", "tap0", "tailscale0", "warp0", "zt123"} {
		if isCountedIface(ignored) {
			t.Fatalf("expected virtual/tunnel interface %q to be ignored", ignored)
		}
	}
	for _, kept := range []string{"eth0", "ens3", "enp1s0", "en0"} {
		if !isCountedIface(kept) {
			t.Fatalf("expected physical interface %q to be counted", kept)
		}
	}
}

func TestParseDefaultRouteIface(t *testing.T) {
	sample := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
wg0	00000000	00000000	0001	0	0	10	00000000	0	0	0
eth0	00000000	0101A8C0	0003	0	0	100	00000000	0	0	0
ens3	00000000	0101A8C0	0003	0	0	50	00000000	0	0	0
docker0	000011AC	00000000	0001	0	0	0	0000FFFF	0	0	0`
	got := parseDefaultRouteIface(sample)
	if got != "ens3" {
		t.Fatalf("expected default physical route iface ens3, got %q", got)
	}
}

func TestCalcDockerStats(t *testing.T) {
	var stats dockerStatsPayload
	stats.CPUStats.CPUUsage.TotalUsage = 2_000_000_000
	stats.PreCPUStats.CPUUsage.TotalUsage = 1_000_000_000
	stats.CPUStats.SystemCPUUsage = 10_000_000_000
	stats.PreCPUStats.SystemCPUUsage = 5_000_000_000
	stats.CPUStats.OnlineCPUs = 2
	stats.MemoryStats.Usage = 256 * 1024 * 1024
	stats.MemoryStats.Limit = 1024 * 1024 * 1024
	stats.MemoryStats.Stats = map[string]uint64{"inactive_file": 56 * 1024 * 1024}

	cpuPct := CalcDockerCPU(stats)
	if cpuPct < 39.9 || cpuPct > 40.1 {
		t.Fatalf("expected 40.0%% CPU, got %.2f%%", cpuPct)
	}
	used, limit := CalcDockerMem(stats)
	if used != 200*1024*1024 || limit != 1024*1024*1024 {
		t.Fatalf("unexpected memory calculation: used=%d limit=%d", used, limit)
	}
}

func TestRunProbesTCPAndHTTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen tcp: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	targets := []ProbeTarget{
		{ID: "t1", Name: "local tcp", Type: "tcp_node", Target: ln.Addr().String()},
		{ID: "t2", Name: "local http", Type: "http_node", Target: srv.URL, ExpectedStatus: 200},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	results := RunProbes(ctx, targets)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	for _, r := range results {
		if !r.OK {
			t.Fatalf("expected probe %s to succeed, got %+v", r.TargetID, r)
		}
	}
}

func TestParseSockstatTCPCount(t *testing.T) {
	s4 := `sockets: used 673
TCP: inuse 543 orphan 6 tw 224 alloc 546 mem 156
UDP: inuse 18 mem 0
`
	s6 := `TCP6: inuse 3
UDP6: inuse 2
`
	cnt, ok := parseSockstatTCPCount(s4, s6)
	if !ok || cnt != 770 {
		t.Fatalf("expected (770, true), got (%d, %v)", cnt, ok)
	}

	cntNoV6, okNoV6 := parseSockstatTCPCount(s4, "")
	if !okNoV6 || cntNoV6 != 767 {
		t.Fatalf("expected (767, true) without sockstat6, got (%d, %v)", cntNoV6, okNoV6)
	}

	if _, badOk := parseSockstatTCPCount("UDP: inuse 5\n", ""); badOk {
		t.Fatalf("expected malformed/missing TCP line to return false")
	}
}

func TestIsAllDigits(t *testing.T) {
	for _, valid := range []string{"1", "42", "98765"} {
		if !isAllDigits(valid) {
			t.Fatalf("expected %q to be all digits", valid)
		}
	}
	for _, invalid := range []string{"", "self", "12a", "net", "."} {
		if isAllDigits(invalid) {
			t.Fatalf("expected %q not to be all digits", invalid)
		}
	}
}

func TestCollectorCollect(t *testing.T) {
	c := NewCollector("/nonexistent/docker.sock", "")
	time.Sleep(150 * time.Millisecond)
	p := c.Collect(context.Background(), nil)
	if p.MemTotal == 0 || p.CPUCores == 0 || p.DiskTotal == 0 {
		t.Fatalf("expected valid host hardware totals, got %+v", p)
	}
}
