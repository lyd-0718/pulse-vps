package main

type ContainerInfo struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Image    string  `json:"image"`
	State    string  `json:"state"`
	Status   string  `json:"status"`
	CPUPct   float64 `json:"cpuPct"`
	MemUsed  uint64  `json:"memUsed"`
	MemLimit uint64  `json:"memLimit"`
}

type ProbeTarget struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Target         string `json:"target"`
	ExpectedStatus int    `json:"expectedStatus"`
}

type NodeProbeResult struct {
	TargetID   string  `json:"targetId"`
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Target     string  `json:"target"`
	OK         bool    `json:"ok"`
	LatencyMs  float64 `json:"latencyMs"`
	LossPct    float64 `json:"lossPct"`
	StatusCode int     `json:"statusCode,omitempty"`
	Ts         int64   `json:"ts"`
}

type AgentReportPayload struct {
	BootID       string            `json:"bootId,omitempty"`
	RunID        string            `json:"runId,omitempty"`
	Seq          uint64            `json:"seq,omitempty"`
	IP           string            `json:"ip,omitempty"`
	IPv6         string            `json:"ipv6,omitempty"`
	OS           string            `json:"os"`
	Arch         string            `json:"arch"`
	Kernel       string            `json:"kernel"`
	AgentVersion string            `json:"agentVersion,omitempty"`
	NetIface     string            `json:"netIface,omitempty"`
	CPUModel     string            `json:"cpuModel"`
	CPUCores   int               `json:"cpuCores"`
	MemTotal   uint64            `json:"memTotal"`
	SwapTotal  uint64            `json:"swapTotal"`
	DiskTotal  uint64            `json:"diskTotal"`
	Uptime     uint64            `json:"uptime"`
	CPUUsage   float64           `json:"cpuUsage"`
	Load1      float64           `json:"load1"`
	Load5      float64           `json:"load5"`
	Load15     float64           `json:"load15"`
	MemUsed    uint64            `json:"memUsed"`
	SwapUsed   uint64            `json:"swapUsed"`
	DiskUsed   uint64            `json:"diskUsed"`
	NetRxSpeed float64           `json:"netRxSpeed"`
	NetTxSpeed float64           `json:"netTxSpeed"`
	NetRxTotal uint64            `json:"netRxTotal"`
	NetTxTotal uint64            `json:"netTxTotal"`
	TCPConns   int               `json:"tcpConns"`
	ProcCount  int               `json:"procCount"`
	Containers       []ContainerInfo   `json:"containers"`
	Probes           []NodeProbeResult `json:"probes"`
	ProxySyncStatus  *ProxySyncStatus  `json:"proxySyncStatus,omitempty"`
	UserTrafficBatch *UserTrafficBatch `json:"userTrafficBatch,omitempty"`
}

type UserTrafficDelta struct {
	ProxyUser string `json:"proxyUser"`
	StdUp     int64  `json:"stdUp,omitempty"`
	StdDown   int64  `json:"stdDown,omitempty"`
	ResUp     int64  `json:"resUp,omitempty"`
	ResDown   int64  `json:"resDown,omitempty"`
}

type UserTrafficBatch struct {
	BatchID    string             `json:"batchId"`
	CapturedAt int64              `json:"capturedAt"`
	Entries    []UserTrafficDelta `json:"entries"`
}

type AgentResponse struct {
	OK                bool          `json:"ok"`
	IntervalSec       int           `json:"intervalSec"`
	ProbeTargets      []ProbeTarget `json:"probeTargets"`
	ProxySyncHash     string        `json:"proxySyncHash,omitempty"`
	AckTrafficBatchID string        `json:"ackTrafficBatchId,omitempty"`
}

type ProxySyncStatus struct {
	State         string `json:"state"` // idle | ok | error
	AppliedHash   string `json:"appliedHash,omitempty"`
	AppliedAt     int64  `json:"appliedAt,omitempty"`
	StdCount      int    `json:"stdCount,omitempty"`
	ResCount      int    `json:"resCount,omitempty"`
	StaticCount   int    `json:"staticCount,omitempty"`
	KeepLegacy    bool   `json:"keepLegacy"`
	StatsDegraded bool   `json:"statsDegraded,omitempty"`
	StatsWarning  string `json:"statsWarning,omitempty"`
	LastError     string `json:"lastError,omitempty"`
	LastAttemptAt int64  `json:"lastAttemptAt,omitempty"`
}

type ProxyUserEntry struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

type AgentProxyUsersResponse struct {
	Hash             string           `json:"hash"`
	ServiceName      string           `json:"serviceName"`
	SingBoxBin       string           `json:"singBoxBin"`
	ConfigPath       string           `json:"configPath"`
	InboundTag       string           `json:"inboundTag"`
	ManageRes        bool             `json:"manageRes"`
	ResOutboundTag   string           `json:"resOutboundTag,omitempty"`
	ResSniffAuthRule bool             `json:"resSniffAuthRule,omitempty"`
	KeepLegacy       bool             `json:"keepLegacy"`
	LegacyStdUsers   []string         `json:"legacyStdUsers,omitempty"`
	LegacyResUsers   []string         `json:"legacyResUsers,omitempty"`
	StatsListen      string           `json:"statsListen,omitempty"`
	StdUsers         []ProxyUserEntry `json:"stdUsers"`
	ResUsers         []ProxyUserEntry `json:"resUsers"`
}
