package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	reSafeServiceName = regexp.MustCompile(`^[A-Za-z0-9@._-]{1,128}$`)
	reSafeTagName     = regexp.MustCompile(`^[A-Za-z0-9@._:-]{1,128}$`)
	reManagedUser     = regexp.MustCompile(`^u_[a-f0-9]{8}$`)
)

type cachedNodeHash struct {
	version      uint64
	configJSON   string
	keepLegacy   bool
	quotaEnforce bool
	cycleKey     string
	hash         string
	cachedAt     time.Time
}

// ProxySyncCoordinator computes per-node AnyTLS user snapshots, enforces least-privilege
// credential scoping, and manages debounce + rolling stagger windows (bypassed immediately
// on urgent revocations such as offboarding, member deletion, token rotation, or role downgrade).
type ProxySyncCoordinator struct {
	store            *Store
	subSync          *SubSyncClient
	debounceDelay    time.Duration
	nowFn            func() time.Time
	roleRestrictedFn func(ctx context.Context, roleID string) (bool, bool) // optional test override

	mu                sync.Mutex
	snapVersion       uint64
	normalChangeAt    time.Time
	urgentSeq         uint64
	lastPublishedHash map[string]string
	nodeUrgentSeq     map[string]uint64
	hashCache         map[string]cachedNodeHash
}

func NewProxySyncCoordinator(store *Store, subSync *SubSyncClient) *ProxySyncCoordinator {
	return &ProxySyncCoordinator{
		store:             store,
		subSync:           subSync,
		debounceDelay:     15 * time.Second,
		nowFn:             time.Now,
		lastPublishedHash: make(map[string]string),
		nodeUrgentSeq:     make(map[string]uint64),
		hashCache:         make(map[string]cachedNodeHash),
	}
}

func (c *ProxySyncCoordinator) now() time.Time {
	if c != nil && c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

// MarkChanged records that member credentials or sync settings changed.
// urgent=true bypasses both debounce and per-node stagger so every enabled VPS reloads immediately.
func (c *ProxySyncCoordinator) MarkChanged(urgent bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snapVersion++
	if urgent {
		c.urgentSeq++
		c.normalChangeAt = time.Time{}
		return
	}
	c.normalChangeAt = c.now()
}

// GenerateProxyUser mints a collision-resistant u_<8hex> AnyTLS username.
func GenerateProxyUser() string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return "u_" + hex.EncodeToString(buf)
}

func parseProxySyncConfig(raw string) *ProxySyncConfigDto {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var cfg ProxySyncConfigDto
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil
	}
	if cfg.ConfigPath == "" {
		return nil
	}
	return &cfg
}

func parseProxySyncStatus(raw string) *ProxySyncStatusDto {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var st ProxySyncStatusDto
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return nil
	}
	if st.State == "" {
		return nil
	}
	return &st
}

func sanitizeStringList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil
	}
	return out
}

func validateAbsolutePath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" || !strings.HasPrefix(p, "/") {
		return "", errors.New("必须是绝对路径")
	}
	if strings.ContainsAny(p, " \t\r\n;|&$`\"'") {
		return "", errors.New("路径包含非法字符")
	}
	clean := filepath.Clean(p)
	if !strings.HasPrefix(clean, "/") || clean == "/" {
		return "", errors.New("路径不合法")
	}
	return clean, nil
}

func ValidateAndNormalizeProxySyncConfig(in ProxySyncConfigDto) (ProxySyncConfigDto, error) {
	cfg := ProxySyncConfigDto{
		Enabled:          in.Enabled,
		ServiceName:      strings.TrimSpace(in.ServiceName),
		SingBoxBin:       strings.TrimSpace(in.SingBoxBin),
		ConfigPath:       strings.TrimSpace(in.ConfigPath),
		InboundTag:       strings.TrimSpace(in.InboundTag),
		ManageRes:        in.ManageRes,
		ResOutboundTag:   strings.TrimSpace(in.ResOutboundTag),
		ResSniffAuthRule: in.ResSniffAuthRule,
		LegacyStdUsers:   sanitizeStringList(in.LegacyStdUsers),
		LegacyResUsers:   sanitizeStringList(in.LegacyResUsers),
		StatsListen:      strings.TrimSpace(in.StatsListen),
		StaggerSec:       clampInt(in.StaggerSec, 0, 120),
	}
	if strings.EqualFold(cfg.StatsListen, "off") {
		cfg.StatsListen = "off"
	}
	if !cfg.Enabled && cfg.ConfigPath == "" && cfg.ServiceName == "" {
		return cfg, nil
	}
	if cfg.StatsListen != "" && cfg.StatsListen != "off" {
		host, portStr, err := net.SplitHostPort(cfg.StatsListen)
		if err != nil {
			return cfg, errors.New("statsListen 必须是 host:port 格式（例如 127.0.0.1:10085），或填 \"off\" 关闭流量统计")
		}
		if host != "127.0.0.1" && host != "::1" && host != "localhost" {
			return cfg, errors.New("statsListen 仅允许绑定回环地址（127.0.0.1 / ::1 / localhost）")
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return cfg, errors.New("statsListen 端口必须在 1 ~ 65535 之间")
		}
	}
	if !reSafeServiceName.MatchString(cfg.ServiceName) {
		return cfg, errors.New("serviceName 仅允许字母、数字及 @._-")
	}
	binPath, err := validateAbsolutePath(cfg.SingBoxBin)
	if err != nil {
		return cfg, fmt.Errorf("singBoxBin %v", err)
	}
	cfg.SingBoxBin = binPath

	cfgPath, err := validateAbsolutePath(cfg.ConfigPath)
	if err != nil {
		return cfg, fmt.Errorf("configPath %v", err)
	}
	cfg.ConfigPath = cfgPath

	if !reSafeTagName.MatchString(cfg.InboundTag) {
		return cfg, errors.New("inboundTag 格式不合法")
	}
	if cfg.ManageRes {
		if !reSafeTagName.MatchString(cfg.ResOutboundTag) {
			return cfg, errors.New("开启家宽管理时必须填写合法的 resOutboundTag")
		}
	} else {
		cfg.ResOutboundTag = ""
		cfg.ResSniffAuthRule = false
		cfg.LegacyResUsers = nil
	}
	return cfg, nil
}

// RoleHasRestricted returns (hasRestricted, knownFromAuthority).
// When Worker roles are available, it is authoritative. Otherwise it falls back to
// known default restricted templates so offline creation still behaves sensibly.
func (c *ProxySyncCoordinator) RoleHasRestricted(ctx context.Context, roleID string, forceRefresh bool) (bool, bool) {
	roleID = strings.TrimSpace(roleID)
	if roleID == "" {
		return false, true
	}
	if c != nil && c.roleRestrictedFn != nil {
		return c.roleRestrictedFn(ctx, roleID)
	}
	if c != nil && c.subSync != nil && c.subSync.Enabled() {
		roles, _, err := c.subSync.FetchRoles(ctx, forceRefresh)
		if len(roles) > 0 {
			for _, rl := range roles {
				if rl.ID == roleID {
					return rl.HasRestricted, true
				}
			}
			// Worker returned a valid role catalog and this role wasn't restricted (or doesn't exist): fail closed.
			if err == nil {
				return false, true
			}
		}
	}
	switch roleID {
	case "admin_full", "member_ai", "router":
		return true, false
	default:
		return false, false
	}
}

func (c *ProxySyncCoordinator) KeepLegacy() bool {
	if c == nil || c.store == nil {
		return true
	}
	return c.store.GetSetting("proxy_legacy_grace_enabled") != "0"
}

func (c *ProxySyncCoordinator) Phase2EnabledAt() int64 {
	if c == nil || c.store == nil {
		return 0
	}
	v, _ := strconv.ParseInt(strings.TrimSpace(c.store.GetSetting("proxy_phase2_enabled_at")), 10, 64)
	return v
}

// EnsureAllMembersProxyCreds ensures every member has a unique proxy_user and proxy_pass_std,
// and keeps proxy_pass_res aligned with whether the member's role includes restricted nodes.
// Returns (changedCount, error).
func (c *ProxySyncCoordinator) EnsureAllMembersProxyCreds(ctx context.Context) (int, error) {
	if c == nil || c.store == nil {
		return 0, errors.New("proxy sync not initialized")
	}

	// Fetch authoritative role catalog when Worker is configured.
	roleRestricted := map[string]bool{}
	rolesAuthoritative := false
	if c.roleRestrictedFn == nil && c.subSync != nil && c.subSync.Enabled() {
		roles, _, err := c.subSync.FetchRoles(ctx, true)
		if err != nil && len(roles) == 0 {
			return 0, fmt.Errorf("无法拉取套餐模板列表，取消补齐个人凭据以防误判家宽权限: %w", err)
		}
		for _, rl := range roles {
			roleRestricted[rl.ID] = rl.HasRestricted
		}
		if len(roles) > 0 {
			rolesAuthoritative = true
		}
	}

	members, err := c.store.ListMembersRaw()
	if err != nil {
		return 0, err
	}

	usedUsers := make(map[string]bool, len(members))
	usedPasses := make(map[string]bool, len(members)*2)
	for _, m := range members {
		if m.proxyUser != "" {
			usedUsers[m.proxyUser] = true
		}
		if m.proxyPassStd != "" {
			usedPasses[m.proxyPassStd] = true
		}
		if m.proxyPassRes != "" {
			usedPasses[m.proxyPassRes] = true
		}
	}

	nextUniqueUser := func() string {
		for i := 0; i < 32; i++ {
			u := GenerateProxyUser()
			if !usedUsers[u] {
				usedUsers[u] = true
				return u
			}
		}
		panic("failed to mint unique proxy user")
	}
	nextUniquePass := func() string {
		for i := 0; i < 32; i++ {
			p := GenerateRawToken(24)
			if !usedPasses[p] {
				usedPasses[p] = true
				return p
			}
		}
		panic("failed to mint unique proxy password")
	}

	now := c.now().UnixMilli()
	tx, err := c.store.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	changed := 0
	for _, m := range members {
		pu := strings.TrimSpace(m.proxyUser)
		pStd := strings.TrimSpace(m.proxyPassStd)
		pRes := strings.TrimSpace(m.proxyPassRes)

		var wantRes bool
		var known bool
		if rolesAuthoritative {
			wantRes = roleRestricted[m.roleID]
			known = true
		} else {
			wantRes, known = c.RoleHasRestricted(ctx, m.roleID, false)
		}

		dirty := false
		if !reManagedUser.MatchString(pu) {
			pu = nextUniqueUser()
			dirty = true
		}
		if pStd == "" {
			pStd = nextUniquePass()
			dirty = true
		}
		if wantRes {
			if pRes == "" || pRes == pStd {
				pRes = nextUniquePass()
				dirty = true
			}
		} else if known && pRes != "" {
			// Only strip residential password when role catalog authoritatively confirms non-restricted.
			pRes = ""
			dirty = true
		}

		if dirty {
			if _, err := tx.Exec(
				`UPDATE members SET proxy_user=?, proxy_pass_std=?, proxy_pass_res=?, updated_at=? WHERE id=?`,
				pu, pStd, pRes, now, m.id,
			); err != nil {
				return 0, err
			}
			changed++
		}
	}

	if changed > 0 {
		_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('sub_sync_dirty', '1')")
	}
	// Mark phase 2 enabled timestamp the first time credentials are provisioned.
	var enabledAtStr string
	_ = tx.QueryRow("SELECT value FROM settings WHERE key = 'proxy_phase2_enabled_at'").Scan(&enabledAtStr)
	if strings.TrimSpace(enabledAtStr) == "" || strings.TrimSpace(enabledAtStr) == "0" {
		_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('proxy_phase2_enabled_at', ?)", strconv.FormatInt(now, 10))
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	tx = nil
	return changed, nil
}

// BuildNodeProxyUsers builds the exact, least-privilege AnyTLS user list and deterministic hash
// for a single node. Returns (nil, nil) if proxy sync is not enabled on this node.
func (c *ProxySyncCoordinator) BuildNodeProxyUsers(node *nodeRow) (*AgentProxyUsersResponse, error) {
	if c == nil || c.store == nil || node == nil {
		return nil, nil
	}
	cfg := parseProxySyncConfig(node.proxySyncConfigJSON)
	if cfg == nil || !cfg.Enabled {
		return nil, nil
	}
	normCfg, err := ValidateAndNormalizeProxySyncConfig(*cfg)
	if err != nil {
		return nil, err
	}

	members, err := c.store.ListMembersRaw()
	if err != nil {
		return nil, err
	}

	enforceQuota := c.store.QuotaEnforceEnabled()
	var (
		defaultQuotaGB float64
		trafficMap     map[string]memberTrafficRaw
	)
	if enforceQuota {
		defaultQuotaGB = c.store.DefaultMemberQuotaGB()
		trafficMap, err = c.store.LoadCycleTrafficMap(trafficCycleKey(c.now()))
		if err != nil {
			return nil, err
		}
	}

	stdUsers := make([]ProxyUserEntry, 0, len(members))
	resUsers := make([]ProxyUserEntry, 0)
	seenPasswords := make(map[string]string, len(members)*2)
	seenNames := make(map[string]bool, len(members)*2)

	for _, m := range members {
		if m.status != "active" {
			continue
		}
		if enforceQuota {
			effBytes := QuotaGBToBytes(ResolveEffectiveQuotaGB(m.quotaGb, defaultQuotaGB))
			if effBytes > 0 && trafficMap[m.id].TotalBytes() >= effBytes {
				continue
			}
		}
		pu := strings.TrimSpace(m.proxyUser)
		pStd := strings.TrimSpace(m.proxyPassStd)
		pRes := strings.TrimSpace(m.proxyPassRes)
		if pu == "" || pStd == "" {
			continue
		}
		if seenNames[pu] {
			return nil, fmt.Errorf("检测到重复的代理用户名 %s", pu)
		}
		if prev, dup := seenPasswords[pStd]; dup {
			return nil, fmt.Errorf("检测到重复的代理密码（%s 与 %s 冲突），已中止下发", prev, pu)
		}
		seenNames[pu] = true
		seenPasswords[pStd] = pu
		stdUsers = append(stdUsers, ProxyUserEntry{Name: pu, Password: pStd})

		if normCfg.ManageRes && pRes != "" {
			resName := pu + "_res"
			if seenNames[resName] {
				return nil, fmt.Errorf("检测到重复的家宽代理用户名 %s", resName)
			}
			if prev, dup := seenPasswords[pRes]; dup {
				return nil, fmt.Errorf("检测到重复的代理密码（%s 与 %s 冲突），已中止下发", prev, resName)
			}
			seenNames[resName] = true
			seenPasswords[pRes] = resName
			resUsers = append(resUsers, ProxyUserEntry{Name: resName, Password: pRes})
		}
	}

	sort.Slice(stdUsers, func(i, j int) bool { return stdUsers[i].Name < stdUsers[j].Name })
	sort.Slice(resUsers, func(i, j int) bool { return resUsers[i].Name < resUsers[j].Name })

	statsListen := normCfg.StatsListen
	if statsListen == "" {
		statsListen = defaultStatsListen
	} else if strings.EqualFold(statsListen, "off") {
		statsListen = ""
	}
	resp := &AgentProxyUsersResponse{
		ServiceName:      normCfg.ServiceName,
		SingBoxBin:       normCfg.SingBoxBin,
		ConfigPath:       normCfg.ConfigPath,
		InboundTag:       normCfg.InboundTag,
		ManageRes:        normCfg.ManageRes,
		ResOutboundTag:   normCfg.ResOutboundTag,
		ResSniffAuthRule: normCfg.ResSniffAuthRule,
		KeepLegacy:       c.KeepLegacy(),
		LegacyStdUsers:   normCfg.LegacyStdUsers,
		LegacyResUsers:   nil,
		StatsListen:      statsListen,
		StdUsers:         stdUsers,
		ResUsers:         resUsers,
	}
	if normCfg.ManageRes {
		resp.LegacyResUsers = normCfg.LegacyResUsers
	}

	canonicalBytes, err := json.Marshal(resp)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(canonicalBytes)
	resp.Hash = hex.EncodeToString(sum[:])
	return resp, nil
}

// EffectiveHashForNode returns the proxySyncHash to send back in POST /api/agent/report.
// Normal edits respect debounce + per-node stagger; urgent revocations release immediately.
func (c *ProxySyncCoordinator) EffectiveHashForNode(node *nodeRow) (string, int) {
	if c == nil || node == nil {
		return "", 0
	}
	cfg := parseProxySyncConfig(node.proxySyncConfigJSON)
	if cfg == nil || !cfg.Enabled {
		return "", 0
	}

	now := c.now()
	keepLegacy := c.KeepLegacy()
	quotaEnforce := c.store.QuotaEnforceEnabled()
	cycleKey := trafficCycleKey(now)
	c.mu.Lock()
	curVer := c.snapVersion
	cached, ok := c.hashCache[node.id]
	c.mu.Unlock()

	var desiredHash string
	if ok && cached.version == curVer && cached.configJSON == node.proxySyncConfigJSON &&
		cached.keepLegacy == keepLegacy && cached.quotaEnforce == quotaEnforce &&
		cached.cycleKey == cycleKey && now.Sub(cached.cachedAt) < 30*time.Second {
		desiredHash = cached.hash
	} else {
		snap, err := c.BuildNodeProxyUsers(node)
		if err != nil || snap == nil {
			return "", 0
		}
		desiredHash = snap.Hash
		c.mu.Lock()
		if c.hashCache == nil {
			c.hashCache = make(map[string]cachedNodeHash)
		}
		c.hashCache[node.id] = cachedNodeHash{
			version:      curVer,
			configJSON:   node.proxySyncConfigJSON,
			keepLegacy:   keepLegacy,
			quotaEnforce: quotaEnforce,
			cycleKey:     cycleKey,
			hash:         desiredHash,
			cachedAt:     now,
		}
		c.mu.Unlock()
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	prevHash := c.lastPublishedHash[node.id]
	if prevHash == "" {
		// Seed from node's last applied hash if server just restarted.
		if st := parseProxySyncStatus(node.proxySyncStatusJSON); st != nil && st.AppliedHash != "" {
			prevHash = st.AppliedHash
			c.lastPublishedHash[node.id] = prevHash
		}
	}

	if desiredHash == prevHash {
		c.nodeUrgentSeq[node.id] = c.urgentSeq
		return desiredHash, 0
	}

	// Urgent revocation bypasses both debounce and stagger completely.
	if c.urgentSeq > c.nodeUrgentSeq[node.id] || c.normalChangeAt.IsZero() {
		c.lastPublishedHash[node.id] = desiredHash
		c.nodeUrgentSeq[node.id] = c.urgentSeq
		return desiredHash, 0
	}

	readyAt := c.normalChangeAt.Add(c.debounceDelay).Add(time.Duration(clampInt(cfg.StaggerSec, 0, 120)) * time.Second)
	if !now.Before(readyAt) {
		c.lastPublishedHash[node.id] = desiredHash
		return desiredHash, 0
	}

	rem := int(readyAt.Sub(now).Seconds()) + 1
	return prevHash, rem
}

func (c *ProxySyncCoordinator) PendingDelayForNode(node *nodeRow, desiredHash string) int {
	if c == nil || node == nil || desiredHash == "" {
		return 0
	}
	cfg := parseProxySyncConfig(node.proxySyncConfigJSON)
	if cfg == nil || !cfg.Enabled {
		return 0
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()

	prevHash := c.lastPublishedHash[node.id]
	if prevHash == "" {
		if st := parseProxySyncStatus(node.proxySyncStatusJSON); st != nil && st.AppliedHash != "" {
			prevHash = st.AppliedHash
		}
	}
	if desiredHash == prevHash || c.urgentSeq > c.nodeUrgentSeq[node.id] || c.normalChangeAt.IsZero() {
		return 0
	}
	readyAt := c.normalChangeAt.Add(c.debounceDelay).Add(time.Duration(clampInt(cfg.StaggerSec, 0, 120)) * time.Second)
	if !now.Before(readyAt) {
		return 0
	}
	return int(readyAt.Sub(now).Seconds()) + 1
}

func (c *ProxySyncCoordinator) noteNodePulled(nodeID, hash string) {
	if c == nil || nodeID == "" || hash == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastPublishedHash[nodeID] = hash
	c.nodeUrgentSeq[nodeID] = c.urgentSeq
}

func (c *ProxySyncCoordinator) BuildOverview(ctx context.Context) (ProxySyncOverviewDto, error) {
	nowMs := c.now().UnixMilli()
	out := ProxySyncOverviewDto{
		KeepLegacy:      c.KeepLegacy(),
		Phase2EnabledAt: c.Phase2EnabledAt(),
		Nodes:           []ProxyNodeOverviewDto{},
		StaleMembers:    []MemberRefreshStatusDto{},
	}

	members, err := c.store.ListMembersRaw()
	if err != nil {
		return out, err
	}
	activeMembers := make([]memberRow, 0, len(members))
	activeIDs := make([]string, 0, len(members))
	for _, m := range members {
		if m.status != "active" {
			continue
		}
		activeMembers = append(activeMembers, m)
		activeIDs = append(activeIDs, m.id)
		out.ActiveMembers++
		if m.proxyUser != "" && m.proxyPassStd != "" {
			out.ProvisionedMembers++
		}
		if m.proxyPassRes != "" {
			out.RestrictedMembers++
		}
	}

	nodes, err := c.store.ListNodesRaw()
	if err != nil {
		return out, err
	}
	for _, n := range nodes {
		cfg := parseProxySyncConfig(n.proxySyncConfigJSON)
		if cfg == nil {
			continue
		}
		st := parseProxySyncStatus(n.proxySyncStatusJSON)
		online := n.lastSeenAt > 0 && nowMs-n.lastSeenAt <= onlineWindowMs
		item := ProxyNodeOverviewDto{
			NodeID:       n.id,
			Name:         n.name,
			Flag:         n.flag,
			Region:       n.region,
			Online:       online,
			AgentVersion: n.agentVersion,
			Config:       cfg,
			Status:       st,
		}
		if cfg.Enabled {
			out.ConfiguredNodes++
			if snap, err := c.BuildNodeProxyUsers(&n); err == nil && snap != nil {
				item.DesiredHash = snap.Hash
				item.PendingDelaySec = c.PendingDelayForNode(&n, snap.Hash)
				if online && st != nil && st.State == "ok" && st.AppliedHash == snap.Hash {
					item.InSync = true
					out.SyncedNodes++
				}
			}
		}
		out.Nodes = append(out.Nodes, item)
	}

	// Compare each active member's latest Worker pull timestamp against phase2EnabledAt.
	hitsMap := map[string][]SubHitDto{}
	if c.subSync != nil && c.subSync.Enabled() && len(activeIDs) > 0 {
		hitCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		for start := 0; start < len(activeIDs); start += 50 {
			end := start + 50
			if end > len(activeIDs) {
				end = len(activeIDs)
			}
			part, err := c.subSync.FetchBatchHits(hitCtx, activeIDs[start:end])
			if err != nil {
				out.HitsCheckError = truncateRunes(err.Error(), 200)
				break
			}
			for k, v := range part {
				hitsMap[k] = v
			}
		}
	}

	for _, m := range activeMembers {
		var latestAt int64
		var latestUA string
		for _, h := range hitsMap[m.id] {
			if h.At > latestAt {
				latestAt = h.At
				latestUA = h.UA
			}
		}
		hasCreds := m.proxyUser != "" && m.proxyPassStd != ""
		refreshed := hasCreds && out.Phase2EnabledAt > 0 && latestAt >= out.Phase2EnabledAt
		if !refreshed {
			out.StaleMembers = append(out.StaleMembers, MemberRefreshStatusDto{
				ID:        m.id,
				Name:      m.name,
				Kind:      m.kind,
				RoleID:    m.roleID,
				LastHitAt: latestAt,
				LastHitUA: latestUA,
				Refreshed: false,
				HasCreds:  hasCreds,
			})
		}
	}
	sort.Slice(out.StaleMembers, func(i, j int) bool {
		if out.StaleMembers[i].LastHitAt != out.StaleMembers[j].LastHitAt {
			return out.StaleMembers[i].LastHitAt < out.StaleMembers[j].LastHitAt
		}
		return out.StaleMembers[i].Name < out.StaleMembers[j].Name
	})

	return out, nil
}

func (srv *Server) registerProxySyncRoutes(mux *http.ServeMux) {
	// Agent pulls its scoped per-user AnyTLS table (authenticated with node Bearer token).
	mux.HandleFunc("GET /api/agent/proxy-users", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		rawToken := ExtractBearerToken(r)
		if rawToken == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Missing Bearer token"})
			return
		}
		node, err := srv.store.GetNodeByTokenHash(HashToken(rawToken))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if node == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid node token"})
			return
		}
		cfg := parseProxySyncConfig(node.proxySyncConfigJSON)
		if cfg == nil || !cfg.Enabled {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Proxy sync not enabled for this node"})
			return
		}
		snap, err := srv.proxySync.BuildNodeProxyUsers(node)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if snap == nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Proxy sync not enabled for this node"})
			return
		}
		srv.proxySync.noteNodePulled(node.id, snap.Hash)
		writeJSON(w, http.StatusOK, snap)
	})

	// Admin reads per-user AnyTLS sync overview across nodes + stale member list.
	mux.HandleFunc("GET /api/proxy-sync/status", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		overview, err := srv.proxySync.BuildOverview(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, overview)
	})

	// Admin updates global Phase 2 settings (keepLegacy switch, backfill creds, optional reset timestamp).
	mux.HandleFunc("PUT /api/proxy-sync/settings", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		var body struct {
			KeepLegacy           *bool `json:"keepLegacy"`
			Backfill             bool  `json:"backfill"`
			ResetPhase2Timestamp bool  `json:"resetPhase2Timestamp"`
		}
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式有误"})
			return
		}

		detail := map[string]any{}
		changedCreds := 0
		if body.Backfill {
			n, err := srv.proxySync.EnsureAllMembersProxyCreds(r.Context())
			if err != nil {
				writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
				return
			}
			changedCreds = n
			detail["backfilled"] = n
		}
		if body.ResetPhase2Timestamp {
			nowStr := strconv.FormatInt(srv.proxySync.now().UnixMilli(), 10)
			if err := srv.store.UpdateSettings(map[string]string{"proxy_phase2_enabled_at": nowStr}); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			detail["resetPhase2Timestamp"] = true
		}
		if body.KeepLegacy != nil {
			if err := srv.store.UpdateSettings(map[string]string{
				"proxy_legacy_grace_enabled": boolToBit(*body.KeepLegacy),
			}); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			detail["keepLegacy"] = *body.KeepLegacy
		}

		if body.Backfill && srv.subSync != nil && srv.subSync.Enabled() {
			_ = srv.subSync.TriggerAndWait(r.Context(), 3*time.Second)
		}
		if body.KeepLegacy != nil || body.Backfill {
			srv.proxySync.MarkChanged(true)
		}
		_ = srv.store.InsertMemberAudit("admin", "admin", "proxy_sync_settings", "", detail, ClientIPFromRequest(r))

		overview, err := srv.proxySync.BuildOverview(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"changedCreds": changedCreds,
			"overview":     overview,
		})
	})

	// Admin binds/updates a VPS node's AnyTLS sing-box sync config.
	mux.HandleFunc("PUT /api/nodes/{id}/proxy-sync", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		nodeID := r.PathValue("id")
		existing, err := srv.store.GetNodeByID(nodeID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if existing == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "节点不存在"})
			return
		}

		var body ProxySyncConfigDto
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式有误"})
			return
		}
		norm, err := ValidateAndNormalizeProxySyncConfig(body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		encoded := ""
		if norm.Enabled || norm.ConfigPath != "" {
			b, _ := json.Marshal(norm)
			encoded = string(b)
		}
		if _, err := srv.store.db.Exec("UPDATE nodes SET proxy_sync_config_json = ? WHERE id = ?", encoded, nodeID); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		srv.proxySync.MarkChanged(true)
		_ = srv.store.InsertMemberAudit("admin", "admin", "node_proxy_sync_config", "", map[string]any{
			"nodeId":    nodeID,
			"nodeName":  existing.name,
			"enabled":   norm.Enabled,
			"manageRes": norm.ManageRes,
		}, ClientIPFromRequest(r))
		srv.hub.TriggerBroadcast()

		updated, _ := srv.store.GetNodeByID(nodeID)
		var dto *NodeDto
		if updated != nil {
			d := mapNodeRow(*updated, time.Now().UnixMilli(), false)
			dto = &d
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "node": dto})
	})
}
