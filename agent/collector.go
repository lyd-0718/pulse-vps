package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

const AgentVersion = "1.3.2"

type Collector struct {
	mu               sync.Mutex
	dockerSock       string
	netIface         string
	bootID           string
	runID            string
	seq              uint64
	prevRx           uint64
	prevTx           uint64
	prevAt           time.Time
	hasNetBaseline   bool
	cachedContainers []ContainerInfo
	lastDockerAt     time.Time
	cachedIP         string
	lastIPAt         time.Time
	ipClient         *http.Client
	staticLoaded     bool
	cachedOS         string
	cachedArch       string
	cachedKernel     string
	cachedCPUModel   string
	cachedCPUCores   int
}

func NewCollector(dockerSock string, preferredIface string) *Collector {
	iface := strings.TrimSpace(preferredIface)
	var bootID string
	if runtime.GOOS == "linux" {
		if iface == "" {
			iface = detectDefaultRouteIface()
		}
		if raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id"); err == nil {
			bootID = strings.TrimSpace(string(raw))
		}
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	c := &Collector{
		dockerSock: dockerSock,
		netIface:   iface,
		bootID:     bootID,
		runID:      hex.EncodeToString(rnd[:]),
		ipClient:   &http.Client{Timeout: 2 * time.Second},
	}
	// Prime CPU percent and network baseline counters.
	_, _ = cpu.Percent(0, false)
	if rx, tx, ok := readPhysicalNetBytes(context.Background(), c.netIface); ok {
		c.prevRx = rx
		c.prevTx = tx
		c.prevAt = time.Now()
		c.hasNetBaseline = true
	}
	return c
}

func (c *Collector) SelectedIface() string {
	if c.netIface != "" {
		return c.netIface
	}
	return "auto-physical"
}

// parseDefaultRouteIface extracts the Linux default-gateway interface (e.g. eth0 / ens3)
// from /proc/net/route text so tunnel/VPN virtual interfaces are never double-counted.
func parseDefaultRouteIface(routeContent string) string {
	scanner := bufio.NewScanner(strings.NewReader(routeContent))
	firstLine := true
	bestIface := ""
	bestMetric := int(^uint(0) >> 1)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if firstLine {
			firstLine = false
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		iface := fields[0]
		dest := fields[1]
		flagsHex := fields[3]
		metricStr := fields[6]
		mask := fields[7]

		if dest != "00000000" || mask != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(flagsHex, 16, 32)
		if err != nil || (flags&0x1) == 0 {
			continue
		}
		if !isCountedIface(iface) {
			continue
		}
		metric, err := strconv.Atoi(metricStr)
		if err != nil {
			metric = 0
		}
		if bestIface == "" || metric < bestMetric {
			bestIface = iface
			bestMetric = metric
		}
	}
	return bestIface
}

func detectDefaultRouteIface() string {
	raw, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	return parseDefaultRouteIface(string(raw))
}

func isCountedIface(name string) bool {
	lower := strings.ToLower(name)
	ignoredPrefixes := []string{
		"lo", "docker", "veth", "br-", "virbr", "cni", "flannel", "cali",
		"wg", "tun", "tap", "tailscale", "warp", "sing", "zt", "sit", "gre", "ip6tnl", "dummy",
		"awdl", "llw", "utun", "anpi", "bridge", "gif", "stf",
	}
	for _, prefix := range ignoredPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	return true
}

func readPhysicalNetBytes(ctx context.Context, targetIface string) (uint64, uint64, bool) {
	counters, err := gnet.IOCountersWithContext(ctx, true)
	if err != nil {
		return 0, 0, false
	}
	if targetIface != "" {
		for _, item := range counters {
			if item.Name == targetIface {
				return item.BytesRecv, item.BytesSent, true
			}
		}
	}
	var rx, tx uint64
	for _, item := range counters {
		if !isCountedIface(item.Name) {
			continue
		}
		rx += item.BytesRecv
		tx += item.BytesSent
	}
	return rx, tx, true
}

func parseSockstatTCPCount(sockstat4, sockstat6 string) (int, bool) {
	var inuse4, tw4 int
	found4 := false
	for _, line := range strings.Split(sockstat4, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "TCP:" {
			for i := 1; i+1 < len(fields); i += 2 {
				val, err := strconv.Atoi(fields[i+1])
				if err != nil || val < 0 {
					continue
				}
				switch fields[i] {
				case "inuse":
					inuse4 = val
					found4 = true
				case "tw":
					tw4 = val
				}
			}
			break
		}
	}
	if !found4 {
		return 0, false
	}
	var inuse6 int
	for _, line := range strings.Split(sockstat6, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "TCP6:" {
			for i := 1; i+1 < len(fields); i += 2 {
				if fields[i] == "inuse" {
					if val, err := strconv.Atoi(fields[i+1]); err == nil && val >= 0 {
						inuse6 = val
					}
					break
				}
			}
			break
		}
	}
	return inuse4 + tw4 + inuse6, true
}

func readLinuxTCPConnCount() (int, bool) {
	b4, err := os.ReadFile("/proc/net/sockstat")
	if err != nil {
		return 0, false
	}
	b6, _ := os.ReadFile("/proc/net/sockstat6")
	return parseSockstatTCPCount(string(b4), string(b6))
}

func isAllDigits(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < '0' || name[i] > '9' {
			return false
		}
	}
	return true
}

func readLinuxProcCount() (int, bool) {
	f, err := os.Open("/proc")
	if err != nil {
		return 0, false
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return 0, false
	}
	cnt := 0
	for _, name := range names {
		if isAllDigits(name) {
			cnt++
		}
	}
	return cnt, true
}

func (c *Collector) resolvePublicIP() string {
	c.mu.Lock()
	if time.Since(c.lastIPAt) < 10*time.Minute && c.cachedIP != "" {
		ip := c.cachedIP
		c.mu.Unlock()
		return ip
	}
	client := c.ipClient
	c.mu.Unlock()

	if client == nil {
		client = &http.Client{Timeout: 2 * time.Second}
	}
	for _, endpoint := range []string{"https://api4.ipify.org", "https://ipv4.icanhazip.com"} {
		resp, err := client.Get(endpoint)
		if err != nil {
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
		resp.Body.Close()
		if err == nil {
			ip := strings.TrimSpace(string(body))
			if ip != "" && !strings.Contains(ip, "<") {
				c.mu.Lock()
				c.cachedIP = ip
				c.lastIPAt = time.Now()
				c.mu.Unlock()
				return ip
			}
		}
	}
	return c.cachedIP
}

func (c *Collector) Collect(ctx context.Context, probes []NodeProbeResult) AgentReportPayload {
	c.mu.Lock()
	c.seq++
	seq := c.seq
	loaded := c.staticLoaded
	c.mu.Unlock()

	payload := AgentReportPayload{
		BootID:       c.bootID,
		RunID:        c.runID,
		Seq:          seq,
		Arch:         runtime.GOARCH,
		AgentVersion: AgentVersion,
		NetIface:     c.SelectedIface(),
		Containers:   []ContainerInfo{},
		Probes:       probes,
	}
	if payload.Probes == nil {
		payload.Probes = []NodeProbeResult{}
	}

	if !loaded {
		var osName, arch, kernel, cpuModel string
		var cores int
		arch = runtime.GOARCH
		if hInfo, err := host.InfoWithContext(ctx); err == nil {
			osName = strings.TrimSpace(hInfo.Platform + " " + hInfo.PlatformVersion)
			if osName == "" {
				osName = hInfo.OS
			}
			kernel = hInfo.KernelVersion
			if hInfo.KernelArch != "" {
				arch = hInfo.KernelArch
			}
		}
		if cnt, err := cpu.CountsWithContext(ctx, true); err == nil {
			cores = cnt
		}
		if cpuInfos, err := cpu.InfoWithContext(ctx); err == nil && len(cpuInfos) > 0 {
			cpuModel = strings.TrimSpace(cpuInfos[0].ModelName)
			if cores == 0 {
				cores = int(cpuInfos[0].Cores)
			}
		}
		c.mu.Lock()
		c.cachedOS = osName
		c.cachedArch = arch
		c.cachedKernel = kernel
		c.cachedCPUModel = cpuModel
		c.cachedCPUCores = cores
		c.staticLoaded = true
		c.mu.Unlock()
	}

	c.mu.Lock()
	payload.OS = c.cachedOS
	payload.Arch = c.cachedArch
	payload.Kernel = c.cachedKernel
	payload.CPUModel = c.cachedCPUModel
	payload.CPUCores = c.cachedCPUCores
	c.mu.Unlock()

	if up, err := host.UptimeWithContext(ctx); err == nil {
		payload.Uptime = up
	}
	if percents, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(percents) > 0 {
		payload.CPUUsage = percents[0]
	}

	if lAvg, err := load.AvgWithContext(ctx); err == nil {
		payload.Load1 = lAvg.Load1
		payload.Load5 = lAvg.Load5
		payload.Load15 = lAvg.Load15
	}

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		payload.MemTotal = vm.Total
		payload.MemUsed = vm.Used
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil {
		payload.SwapTotal = sw.Total
		payload.SwapUsed = sw.Used
	}
	if du, err := disk.UsageWithContext(ctx, "/"); err == nil {
		payload.DiskTotal = du.Total
		payload.DiskUsed = du.Used
	}

	if runtime.GOOS == "linux" {
		if cnt, ok := readLinuxProcCount(); ok {
			payload.ProcCount = cnt
		} else if pids, err := process.PidsWithContext(ctx); err == nil {
			payload.ProcCount = len(pids)
		}
		if cnt, ok := readLinuxTCPConnCount(); ok {
			payload.TCPConns = cnt
		} else if conns, err := gnet.ConnectionsWithContext(ctx, "tcp"); err == nil {
			payload.TCPConns = len(conns)
		}
	} else {
		if pids, err := process.PidsWithContext(ctx); err == nil {
			payload.ProcCount = len(pids)
		}
		if conns, err := gnet.ConnectionsWithContext(ctx, "tcp"); err == nil {
			payload.TCPConns = len(conns)
		}
	}

	now := time.Now()
	if rx, tx, ok := readPhysicalNetBytes(ctx, c.netIface); ok {
		payload.NetRxTotal = rx
		payload.NetTxTotal = tx
		c.mu.Lock()
		if c.hasNetBaseline {
			elapsed := now.Sub(c.prevAt).Seconds()
			if elapsed > 0.2 {
				if rx >= c.prevRx {
					payload.NetRxSpeed = float64(rx-c.prevRx) / elapsed
				}
				if tx >= c.prevTx {
					payload.NetTxSpeed = float64(tx-c.prevTx) / elapsed
				}
			}
		}
		c.prevRx = rx
		c.prevTx = tx
		c.prevAt = now
		c.hasNetBaseline = true
		c.mu.Unlock()
	} else {
		// Never report 0 cumulative bytes on a transient counter read failure when a baseline exists.
		c.mu.Lock()
		if c.hasNetBaseline {
			payload.NetRxTotal = c.prevRx
			payload.NetTxTotal = c.prevTx
		}
		c.mu.Unlock()
	}

	payload.IP = c.resolvePublicIP()

	c.mu.Lock()
	shouldRefreshDocker := time.Since(c.lastDockerAt) >= 25*time.Second || c.lastDockerAt.IsZero()
	cached := c.cachedContainers
	c.mu.Unlock()

	if shouldRefreshDocker {
		fresh := CollectDockerContainers(ctx, c.dockerSock)
		c.mu.Lock()
		c.cachedContainers = fresh
		c.lastDockerAt = time.Now()
		c.mu.Unlock()
		payload.Containers = fresh
	} else if cached != nil {
		payload.Containers = cached
	}

	return payload
}
