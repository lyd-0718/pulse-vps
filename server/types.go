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

// SparkPoint encodes [tsMs, cpuPct, rxBytesPerSec, txBytesPerSec]
type SparkPoint [4]any

type NodeDto struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	TokenHint       string            `json:"tokenHint"`
	Region          string            `json:"region"`
	Flag            string            `json:"flag"`
	Provider        string            `json:"provider"`
	Tags            []string          `json:"tags"`
	SortOrder       int               `json:"sortOrder"`
	Online          bool              `json:"online"`
	LastSeenAt      int64             `json:"lastSeenAt"`
	Uptime          int64             `json:"uptime"`
	IP              string            `json:"ip"`
	IPv6            string            `json:"ipv6"`
	OS              string            `json:"os"`
	Arch            string            `json:"arch"`
	Kernel          string            `json:"kernel"`
	AgentVersion    string            `json:"agentVersion,omitempty"`
	NetIface        string            `json:"netIface,omitempty"`
	CPUModel        string            `json:"cpuModel"`
	CPUCores        int               `json:"cpuCores"`
	MemTotal        int64             `json:"memTotal"`
	SwapTotal       int64             `json:"swapTotal"`
	DiskTotal       int64             `json:"diskTotal"`
	CPUUsage        float64           `json:"cpuUsage"`
	Load1           float64           `json:"load1"`
	Load5           float64           `json:"load5"`
	Load15          float64           `json:"load15"`
	MemUsed         int64             `json:"memUsed"`
	SwapUsed        int64             `json:"swapUsed"`
	DiskUsed        int64             `json:"diskUsed"`
	NetRxSpeed      float64           `json:"netRxSpeed"`
	NetTxSpeed      float64           `json:"netTxSpeed"`
	NetRxTotal      int64             `json:"netRxTotal"`
	NetTxTotal      int64             `json:"netTxTotal"`
	TCPConns        int               `json:"tcpConns"`
	ProcCount       int               `json:"procCount"`
	Containers      []ContainerInfo   `json:"containers"`
	NodeProbes      []NodeProbeResult `json:"nodeProbes"`
	Sparkline       []SparkPoint      `json:"sparkline"`
	TrafficLimitGb  float64           `json:"trafficLimitGb"`
	TrafficMode     string            `json:"trafficMode"`
	TrafficUnitBase int               `json:"trafficUnitBase"`
	TrafficResetDay int               `json:"trafficResetDay"`
	TrafficCycleKey string            `json:"trafficCycleKey"`
	TrafficRxCycle  int64             `json:"trafficRxCycle"`
	TrafficTxCycle  int64             `json:"trafficTxCycle"`
	TrafficUsedByte int64             `json:"trafficUsedBytes"`
	Price           float64           `json:"price"`
	Currency        string            `json:"currency"`
	BillingCycle    string            `json:"billingCycle"`
	PurchaseDate    string            `json:"purchaseDate"`
	ExpireDate      string            `json:"expireDate"`
	AutoRenew       bool              `json:"autoRenew"`
	RenewURL        string            `json:"renewUrl,omitempty"`
	Notes           string              `json:"notes"`
	TrafficForecast *TrafficForecast    `json:"trafficForecast,omitempty"`
	ProxySyncConfig *ProxySyncConfigDto `json:"proxySyncConfig,omitempty"`
	ProxySyncStatus *ProxySyncStatusDto `json:"proxySyncStatus,omitempty"`
}

type NodeUpsertPayload struct {
	Name            *string   `json:"name"`
	Region          *string   `json:"region"`
	Flag            *string   `json:"flag"`
	Provider        *string   `json:"provider"`
	Tags            *[]string `json:"tags"`
	SortOrder       *int      `json:"sortOrder"`
	TrafficLimitGb  *float64  `json:"trafficLimitGb"`
	TrafficMode     *string   `json:"trafficMode"`
	TrafficUnitBase *int      `json:"trafficUnitBase"`
	TrafficResetDay *int      `json:"trafficResetDay"`
	CalibrateRxGb   *float64  `json:"calibrateRxGb"`
	CalibrateTxGb   *float64  `json:"calibrateTxGb"`
	Price           *float64  `json:"price"`
	Currency        *string   `json:"currency"`
	BillingCycle    *string   `json:"billingCycle"`
	PurchaseDate    *string   `json:"purchaseDate"`
	ExpireDate      *string   `json:"expireDate"`
	AutoRenew       *bool     `json:"autoRenew"`
	RenewURL        *string   `json:"renewUrl"`
	Notes           *string   `json:"notes"`
}

type ProbeSummary struct {
	CTMs   *float64 `json:"ctMs,omitempty"`
	CUMs   *float64 `json:"cuMs,omitempty"`
	CMMs   *float64 `json:"cmMs,omitempty"`
	CTLoss *float64 `json:"ctLoss,omitempty"`
	CULoss *float64 `json:"cuLoss,omitempty"`
	CMLoss *float64 `json:"cmLoss,omitempty"`
}

type HistoryPoint struct {
	Ts      int64         `json:"ts"`
	CPU     float64       `json:"cpu"`
	MemPct  float64       `json:"memPct"`
	SwapPct float64       `json:"swapPct"`
	DiskPct float64       `json:"diskPct"`
	Load1   float64       `json:"load1"`
	RxSpeed float64       `json:"rxSpeed"`
	TxSpeed float64       `json:"txSpeed"`
	Probes  *ProbeSummary `json:"probes,omitempty"`
}

type ProbeTargetDto struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Target         string `json:"target"`
	ExpectedStatus int    `json:"expectedStatus"`
	Enabled        bool   `json:"enabled"`
	// TLS certificate of an https target, read while probing it (0 / empty until first seen)
	CertNotAfter  int64  `json:"certNotAfter,omitempty"`
	CertIssuer    string `json:"certIssuer,omitempty"`
	CertCheckedAt int64  `json:"certCheckedAt,omitempty"`
	CertError     string `json:"certError,omitempty"`
}

type EdgeProbeRecord struct {
	Ts         int64  `json:"ts"`
	OK         bool   `json:"ok"`
	StatusCode int    `json:"statusCode"`
	LatencyMs  int64  `json:"latencyMs"`
	Error      string `json:"error,omitempty"`
}

type AlertConfig struct {
	Enabled        bool   `json:"enabled"`
	Channel        string `json:"channel"` // telegram | feishu | webhook
	WebhookURL     string `json:"webhookUrl"`
	TelegramToken  string `json:"telegramToken"`
	TelegramChatID string `json:"telegramChatId"`
	TrafficWarnPct int    `json:"trafficWarnPct"`
	ExpireWarnDays int    `json:"expireWarnDays"`
	NotifyOffline  bool   `json:"notifyOffline"`
	NotifyEdgeDown bool   `json:"notifyEdgeDown"`
}

type QuickLink struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type SettingsDto struct {
	SiteTitle       string       `json:"siteTitle"`
	SiteDomain      string       `json:"siteDomain"`
	PublicAccess    string       `json:"publicAccess"`
	DisplayCurrency string       `json:"displayCurrency"`
	QuickLinks      []QuickLink  `json:"quickLinks,omitempty"`
	Alerts          *AlertConfig `json:"alerts,omitempty"`
}

type BootstrapResponse struct {
	Settings         SettingsDto                  `json:"settings"`
	Authenticated    bool                         `json:"authenticated"`
	RequiresAuth     bool                         `json:"requiresAuth,omitempty"`
	ServerTime       int64                        `json:"serverTime"`
	ServerMode       string                       `json:"serverMode,omitempty"`
	Nodes            []NodeDto                    `json:"nodes"`
	ProbeTargets     []ProbeTargetDto             `json:"probeTargets"`
	EdgeProbeHistory map[string][]EdgeProbeRecord `json:"edgeProbeHistory"`
}

type AgentReportPayload struct {
	BootID       string            `json:"bootId,omitempty"`
	RunID        string            `json:"runId,omitempty"`
	Seq          int64             `json:"seq,omitempty"`
	IP           string            `json:"ip,omitempty"`
	IPv6         string            `json:"ipv6,omitempty"`
	OS           string            `json:"os"`
	Arch         string            `json:"arch"`
	Kernel       string            `json:"kernel"`
	AgentVersion string            `json:"agentVersion,omitempty"`
	NetIface     string            `json:"netIface,omitempty"`
	CPUModel     string            `json:"cpuModel"`
	CPUCores     int               `json:"cpuCores"`
	MemTotal     int64             `json:"memTotal"`
	SwapTotal    int64             `json:"swapTotal"`
	DiskTotal    int64             `json:"diskTotal"`
	Uptime       int64             `json:"uptime"`
	CPUUsage     float64           `json:"cpuUsage"`
	Load1        float64           `json:"load1"`
	Load5        float64           `json:"load5"`
	Load15       float64           `json:"load15"`
	MemUsed      int64             `json:"memUsed"`
	SwapUsed     int64             `json:"swapUsed"`
	DiskUsed     int64             `json:"diskUsed"`
	NetRxSpeed   float64           `json:"netRxSpeed"`
	NetTxSpeed   float64           `json:"netTxSpeed"`
	NetRxTotal   int64             `json:"netRxTotal"`
	NetTxTotal   int64             `json:"netTxTotal"`
	TCPConns     int               `json:"tcpConns"`
	ProcCount    int               `json:"procCount"`
	Containers       []ContainerInfo     `json:"containers"`
	Probes           []NodeProbeResult   `json:"probes"`
	ProxySyncStatus  *ProxySyncStatusDto `json:"proxySyncStatus,omitempty"`
	UserTrafficBatch *UserTrafficBatch   `json:"userTrafficBatch,omitempty"`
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

type MemberTrafficDto struct {
	CycleKey         string  `json:"cycleKey"`
	ResetAt          int64   `json:"resetAt"`
	QuotaGb          float64 `json:"quotaGb"`
	EffectiveQuotaGb float64 `json:"effectiveQuotaGb"`
	QuotaBytes       int64   `json:"quotaBytes"`
	StdUp            int64   `json:"stdUp"`
	StdDown          int64   `json:"stdDown"`
	ResUp            int64   `json:"resUp"`
	ResDown          int64   `json:"resDown"`
	UsedBytes        int64   `json:"usedBytes"`
	RemainingBytes   int64   `json:"remainingBytes"`
	UsagePct         float64 `json:"usagePct"`
	Exceeded         bool    `json:"exceeded"`
	Enforced         bool    `json:"enforced"`
	UpdatedAt        int64   `json:"updatedAt"`
}

type MemberTrafficMonthlyRow struct {
	CycleKey  string `json:"cycleKey"`
	StdUp     int64  `json:"stdUp"`
	StdDown   int64  `json:"stdDown"`
	ResUp     int64  `json:"resUp"`
	ResDown   int64  `json:"resDown"`
	UsedBytes int64  `json:"usedBytes"`
	UpdatedAt int64  `json:"updatedAt"`
}

type MemberTrafficDailyRow struct {
	DayKey    string `json:"dayKey"`
	StdBytes  int64  `json:"stdBytes"`
	ResBytes  int64  `json:"resBytes"`
	UsedBytes int64  `json:"usedBytes"`
}

type MemberDto struct {
	ID                string `json:"id"`
	Kind              string `json:"kind"` // human | device
	LarkOpenID        string `json:"larkOpenId,omitempty"`
	LarkBound         bool   `json:"larkBound"`
	Name              string `json:"name"`
	Email             string `json:"email,omitempty"`
	AvatarURL         string `json:"avatarUrl,omitempty"`
	Status            string `json:"status"` // active | disabled
	RoleID            string `json:"roleId"`
	SubToken          string `json:"subToken,omitempty"`
	SubTokenHint      string `json:"subTokenHint"`
	SubTokenRotatedAt int64  `json:"subTokenRotatedAt"`
	ProxyUser         string `json:"proxyUser,omitempty"`
	HasProxyPassStd   bool   `json:"hasProxyPassStd"`
	HasProxyPassRes   bool   `json:"hasProxyPassRes"`
	LegacyProfileID   string `json:"legacyProfileId,omitempty"`
	LastLoginAt       int64             `json:"lastLoginAt"`
	CreatedAt         int64             `json:"createdAt"`
	UpdatedAt         int64             `json:"updatedAt"`
	Notes             string            `json:"notes,omitempty"`
	QuotaGb           float64           `json:"quotaGb"`
	Traffic           *MemberTrafficDto `json:"traffic,omitempty"`
}

type MemberUpsertPayload struct {
	Kind    *string  `json:"kind"`
	Name    *string  `json:"name"`
	Email   *string  `json:"email"`
	RoleID  *string  `json:"roleId"`
	Status  *string  `json:"status"`
	Notes   *string  `json:"notes"`
	QuotaGb *float64 `json:"quotaGb"`
}

type MemberAuditDto struct {
	ID             int64  `json:"id"`
	ActorType      string `json:"actorType"`
	ActorID        string `json:"actorId"`
	Action         string `json:"action"`
	TargetMemberID string `json:"targetMemberId,omitempty"`
	DetailJSON     string `json:"detailJson,omitempty"`
	IP             string `json:"ip,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
}

type SubRoleDto struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Mode          string `json:"mode"`
	HasRestricted bool   `json:"hasRestricted"`
	MemberCount   int    `json:"memberCount"`
}

type SubHitDto struct {
	UA      string `json:"ua"`
	IP      string `json:"ip"`
	Fmt     string `json:"fmt"`
	At      int64  `json:"at"`
	First   int64  `json:"first"`
	Country string `json:"country,omitempty"`
	City    string `json:"city,omitempty"`
}

type SubSyncStatusDto struct {
	Configured     bool   `json:"configured"`
	WorkerURL      string `json:"workerUrl,omitempty"`
	WorkerManaged  bool   `json:"workerManaged"`
	Dirty          bool   `json:"dirty"`
	Hash           string `json:"hash,omitempty"`
	LastSyncedAt   int64  `json:"lastSyncedAt"`
	LastError      string `json:"lastError,omitempty"`
	LarkEnabled    bool   `json:"larkEnabled"`
	AutoProvision   bool    `json:"autoProvision"`
	DefaultRoleID   string  `json:"defaultRoleId"`
	AllowedDomains  string  `json:"allowedDomains,omitempty"`
	DefaultQuotaGb  float64 `json:"defaultQuotaGb"`
	QuotaEnforce    bool    `json:"quotaEnforce"`
	TrafficCycleKey string  `json:"trafficCycleKey"`
	NextResetAt     int64   `json:"nextResetAt"`
}

type LegacyProfileDto struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Token           string `json:"token"`
	Enabled         bool   `json:"enabled"`
	RoleID          string `json:"roleId,omitempty"`
	Mode            string `json:"mode,omitempty"`
	Note            string `json:"note,omitempty"`
	HasCustomPols   bool   `json:"hasCustomPols"`
	AlreadyImported bool   `json:"alreadyImported"`
}

type LegacyImportItem struct {
	LegacyID string `json:"legacyId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Email    string `json:"email"`
	RoleID   string `json:"roleId"`
	Status   string `json:"status"`
	Notes    string `json:"notes"`
}

type MeResponse struct {
	Authenticated bool        `json:"authenticated"`
	LarkEnabled   bool        `json:"larkEnabled"`
	SubWorkerURL  string      `json:"subWorkerUrl,omitempty"`
	Member        *MemberDto  `json:"member,omitempty"`
	Role          *SubRoleDto `json:"role,omitempty"`
	SyncNotice    bool        `json:"syncNotice,omitempty"`
	SiteTitle     string      `json:"siteTitle"`
}

type MembersListResponse struct {
	Members []MemberDto      `json:"members"`
	Roles   []SubRoleDto     `json:"roles"`
	Sync    SubSyncStatusDto `json:"sync"`
}

type EmbedSessionResponse struct {
	URL        string `json:"url"`
	DirectURL  string `json:"directUrl"`
	ExpiresAt  int64  `json:"expiresAt"`
	Configured bool   `json:"configured"`
}

type ProxySyncConfigDto struct {
	Enabled          bool     `json:"enabled"`
	ServiceName      string   `json:"serviceName"`
	SingBoxBin       string   `json:"singBoxBin"`
	ConfigPath       string   `json:"configPath"`
	InboundTag       string   `json:"inboundTag"`
	ManageRes        bool     `json:"manageRes"`
	ResOutboundTag   string   `json:"resOutboundTag,omitempty"`
	ResSniffAuthRule bool     `json:"resSniffAuthRule,omitempty"`
	LegacyStdUsers   []string `json:"legacyStdUsers,omitempty"`
	LegacyResUsers   []string `json:"legacyResUsers,omitempty"`
	StatsListen      string   `json:"statsListen,omitempty"`
	StaggerSec       int      `json:"staggerSec,omitempty"`
}

type ProxySyncStatusDto struct {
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

type ProxyNodeOverviewDto struct {
	NodeID          string              `json:"nodeId"`
	Name            string              `json:"name"`
	Flag            string              `json:"flag"`
	Region          string              `json:"region"`
	Online          bool                `json:"online"`
	AgentVersion    string              `json:"agentVersion,omitempty"`
	Config          *ProxySyncConfigDto `json:"config,omitempty"`
	Status          *ProxySyncStatusDto `json:"status,omitempty"`
	DesiredHash     string              `json:"desiredHash,omitempty"`
	InSync          bool                `json:"inSync"`
	PendingDelaySec int                 `json:"pendingDelaySec,omitempty"`
}

type MemberRefreshStatusDto struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	RoleID    string `json:"roleId"`
	LastHitAt int64  `json:"lastHitAt"`
	LastHitUA string `json:"lastHitUa,omitempty"`
	Refreshed bool   `json:"refreshed"`
	HasCreds  bool   `json:"hasCreds"`
}

type ProxySyncOverviewDto struct {
	KeepLegacy         bool                     `json:"keepLegacy"`
	Phase2EnabledAt    int64                    `json:"phase2EnabledAt"`
	ActiveMembers      int                      `json:"activeMembers"`
	ProvisionedMembers int                      `json:"provisionedMembers"`
	RestrictedMembers  int                      `json:"restrictedMembers"`
	ConfiguredNodes    int                      `json:"configuredNodes"`
	SyncedNodes        int                      `json:"syncedNodes"`
	Nodes              []ProxyNodeOverviewDto   `json:"nodes"`
	StaleMembers       []MemberRefreshStatusDto `json:"staleMembers"`
	HitsCheckError     string                   `json:"hitsCheckError,omitempty"`
}
