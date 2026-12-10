package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	onlineWindowMs    = 45_000
	historyIntervalMs = 60_000
)

type Store struct {
	db *sql.DB
	// Last sampler tick at which every healthy host was silent at once (see SampleNodeAvailability)
	fleetSilentAt int64

	probeCacheMu            sync.RWMutex
	cachedEnabledNodeProbes []ProbeTargetDto
	probeCacheValid         bool
}

func OpenStore(dbPath string) (*Store, error) {
	if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite single-writer safety
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`INSERT OR IGNORE INTO settings (key, value) VALUES
			('site_title', 'Prism'),
			('site_domain', 'vps.ydiws.xyz'),
			('public_access', 'masked'),
			('display_currency', 'CNY'),
			('quick_links_json', '[{"name":"聚合订阅","url":"https://sub.ydiws.xyz/admin"}]'),
			('alert_enabled', '0'),
			('alert_channel', 'telegram'),
			('alert_webhook_url', ''),
			('alert_tg_token', ''),
			('alert_tg_chat_id', ''),
			('alert_traffic_pct', '85'),
			('alert_expire_days', '7'),
			('alert_notify_offline', '1'),
			('alert_notify_edge', '1'),
			('default_member_role', 'member_basic'),
			('lark_auto_provision', '1'),
			('sub_sync_dirty', '0'),
			('sub_sync_hash', ''),
			('sub_sync_last_at', '0'),
			('sub_sync_last_err', ''),
			('proxy_legacy_grace_enabled', '1'),
			('proxy_phase2_enabled_at', '0'),
			('default_member_quota_gb', '500'),
			('quota_enforce_enabled', '0')`,
		`CREATE TABLE IF NOT EXISTS nodes (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			token_hash TEXT NOT NULL UNIQUE,
			token_hint TEXT DEFAULT '',
			region TEXT DEFAULT 'HK',
			flag TEXT DEFAULT '🇭🇰',
			provider TEXT DEFAULT '',
			tags_json TEXT DEFAULT '[]',
			sort_order INTEGER DEFAULT 0,
			ip TEXT DEFAULT '',
			ipv6 TEXT DEFAULT '',
			os TEXT DEFAULT '',
			arch TEXT DEFAULT '',
			kernel TEXT DEFAULT '',
			cpu_model TEXT DEFAULT '',
			cpu_cores INTEGER DEFAULT 0,
			mem_total INTEGER DEFAULT 0,
			swap_total INTEGER DEFAULT 0,
			disk_total INTEGER DEFAULT 0,
			last_seen_at INTEGER DEFAULT 0,
			uptime INTEGER DEFAULT 0,
			cpu_usage REAL DEFAULT 0,
			load1 REAL DEFAULT 0,
			load5 REAL DEFAULT 0,
			load15 REAL DEFAULT 0,
			mem_used INTEGER DEFAULT 0,
			swap_used INTEGER DEFAULT 0,
			disk_used INTEGER DEFAULT 0,
			net_rx_speed REAL DEFAULT 0,
			net_tx_speed REAL DEFAULT 0,
			net_rx_total INTEGER DEFAULT 0,
			net_tx_total INTEGER DEFAULT 0,
			tcp_conns INTEGER DEFAULT 0,
			proc_count INTEGER DEFAULT 0,
			containers_json TEXT DEFAULT '[]',
			node_probes_json TEXT DEFAULT '[]',
			sparkline_json TEXT DEFAULT '[]',
			traffic_limit_gb REAL DEFAULT 1000,
			traffic_mode TEXT DEFAULT 'both',
			traffic_unit_base INTEGER NOT NULL DEFAULT 1024,
			traffic_reset_day INTEGER DEFAULT 1,
			traffic_cycle_key TEXT DEFAULT '',
			traffic_rx_cycle INTEGER DEFAULT 0,
			traffic_tx_cycle INTEGER DEFAULT 0,
			last_raw_rx INTEGER DEFAULT 0,
			last_raw_tx INTEGER DEFAULT 0,
			price REAL DEFAULT 0,
			currency TEXT DEFAULT 'USD',
			billing_cycle TEXT DEFAULT 'monthly',
			purchase_date TEXT DEFAULT '',
			expire_date TEXT DEFAULT '',
			auto_renew INTEGER DEFAULT 0,
			renew_url TEXT DEFAULT '',
			notes TEXT DEFAULT '',
			last_history_at INTEGER DEFAULT 0,
			created_at INTEGER NOT NULL,
			agent_version TEXT DEFAULT '',
			net_iface TEXT DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS metrics_history (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			node_id TEXT NOT NULL,
			ts INTEGER NOT NULL,
			cpu REAL DEFAULT 0,
			mem_pct REAL DEFAULT 0,
			swap_pct REAL DEFAULT 0,
			disk_pct REAL DEFAULT 0,
			load1 REAL DEFAULT 0,
			rx_speed REAL DEFAULT 0,
			tx_speed REAL DEFAULT 0,
			probes_json TEXT DEFAULT '{}'
		)`,
		`CREATE INDEX IF NOT EXISTS idx_metrics_node_ts ON metrics_history(node_id, ts)`,
		`CREATE TABLE IF NOT EXISTS probe_targets (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			target TEXT NOT NULL,
			expected_status INTEGER DEFAULT 200,
			enabled INTEGER DEFAULT 1,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS edge_probe_history (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			target_id TEXT NOT NULL,
			ts INTEGER NOT NULL,
			ok INTEGER NOT NULL,
			status_code INTEGER DEFAULT 0,
			latency_ms INTEGER DEFAULT 0,
			error TEXT DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_edge_probe_target_ts ON edge_probe_history(target_id, ts)`,
		`CREATE TABLE IF NOT EXISTS alert_state (
			key TEXT PRIMARY KEY,
			active INTEGER NOT NULL DEFAULT 0,
			last_notified_at INTEGER NOT NULL DEFAULT 0,
			last_value TEXT DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS members (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL DEFAULT 'human',
			lark_open_id TEXT UNIQUE,
			lark_union_id TEXT DEFAULT '',
			lark_tenant_key TEXT DEFAULT '',
			name TEXT NOT NULL,
			email TEXT DEFAULT NULL COLLATE NOCASE UNIQUE,
			avatar_url TEXT DEFAULT '',
			status TEXT NOT NULL DEFAULT 'active',
			role_id TEXT NOT NULL DEFAULT 'member_basic',
			sub_token TEXT NOT NULL UNIQUE,
			sub_token_rotated_at INTEGER NOT NULL DEFAULT 0,
			session_version INTEGER NOT NULL DEFAULT 1,
			proxy_user TEXT UNIQUE,
			proxy_pass_std TEXT DEFAULT '',
			proxy_pass_res TEXT DEFAULT '',
			legacy_profile_id TEXT DEFAULT '',
			last_login_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			notes TEXT DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS member_audit_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			actor_type TEXT NOT NULL,
			actor_id TEXT NOT NULL,
			action TEXT NOT NULL,
			target_member_id TEXT DEFAULT '',
			detail_json TEXT DEFAULT '{}',
			ip TEXT DEFAULT '',
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_created ON member_audit_logs(created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_nodes_token_hash ON nodes(token_hash)`,
		`CREATE INDEX IF NOT EXISTS idx_edge_probe_ts ON edge_probe_history(ts)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_target_created ON member_audit_logs(target_member_id, created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS member_traffic_monthly (
			member_id TEXT NOT NULL,
			cycle_key TEXT NOT NULL,
			std_up INTEGER NOT NULL DEFAULT 0,
			std_down INTEGER NOT NULL DEFAULT 0,
			res_up INTEGER NOT NULL DEFAULT 0,
			res_down INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (member_id, cycle_key)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_member_traffic_monthly_cycle ON member_traffic_monthly(cycle_key)`,
		`CREATE TABLE IF NOT EXISTS member_traffic_daily (
			member_id TEXT NOT NULL,
			day_key TEXT NOT NULL,
			std_bytes INTEGER NOT NULL DEFAULT 0,
			res_bytes INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (member_id, day_key)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_member_traffic_daily_day ON member_traffic_daily(day_key)`,
		`CREATE TABLE IF NOT EXISTS member_traffic_batches (
			node_id TEXT NOT NULL,
			batch_id TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			PRIMARY KEY (node_id, batch_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_member_traffic_batches_created ON member_traffic_batches(created_at)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate failed: %w", err)
		}
	}

	// Idempotent column additions for databases imported from D1
	alterCols := []string{
		"ALTER TABLE nodes ADD COLUMN traffic_unit_base INTEGER NOT NULL DEFAULT 1024",
		"ALTER TABLE nodes ADD COLUMN agent_version TEXT DEFAULT ''",
		"ALTER TABLE nodes ADD COLUMN net_iface TEXT DEFAULT ''",
		"ALTER TABLE nodes ADD COLUMN renew_url TEXT DEFAULT ''",
		"ALTER TABLE nodes ADD COLUMN last_boot_id TEXT DEFAULT ''",
		"ALTER TABLE nodes ADD COLUMN last_run_id TEXT DEFAULT ''",
		"ALTER TABLE nodes ADD COLUMN last_seq INTEGER DEFAULT 0",
		"ALTER TABLE nodes ADD COLUMN proxy_sync_config_json TEXT DEFAULT ''",
		"ALTER TABLE nodes ADD COLUMN proxy_sync_status_json TEXT DEFAULT ''",
		"ALTER TABLE metrics_history ADD COLUMN probes_json TEXT DEFAULT '{}'",
		"ALTER TABLE members ADD COLUMN quota_gb REAL NOT NULL DEFAULT -1",
	}
	for _, q := range alterCols {
		_, _ = s.db.Exec(q)
	}
	return s.migrateInsights()
}

func maskIP(ip string) string {
	if ip == "" {
		return ""
	}
	if strings.Contains(ip, ":") {
		parts := strings.Split(ip, ":")
		if len(parts) >= 2 {
			return parts[0] + ":" + parts[1] + ":*:*"
		}
		return "*:*"
	}
	parts := strings.Split(ip, ".")
	if len(parts) == 4 {
		return parts[0] + "." + parts[1] + ".*.*"
	}
	return "***.***.***"
}

func daysInMonthUTC(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func computeCycleKey(nowMs int64, resetDay int) string {
	safeDay := resetDay
	if safeDay < 1 {
		safeDay = 1
	} else if safeDay > 31 {
		safeDay = 31
	}
	t := time.UnixMilli(nowMs).UTC().Add(8 * time.Hour)
	year := t.Year()
	month := t.Month()
	day := t.Day()
	effReset := safeDay
	if dim := daysInMonthUTC(year, month); effReset > dim {
		effReset = dim
	}
	if day < effReset {
		month--
		if month < time.January {
			month = time.December
			year--
		}
	}
	return fmt.Sprintf("%04d-%02d", year, int(month))
}

func normalizeUnitBase(val int, fallback int) int {
	if val == 1000 {
		return 1000
	}
	if val == 1024 {
		return 1024
	}
	return fallback
}

func computeTrafficUsed(rx, tx int64, mode string) int64 {
	switch mode {
	case "tx":
		return tx
	case "max":
		if rx > tx {
			return rx
		}
		return tx
	default:
		return rx + tx
	}
}

func parseIntDefault(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}

func (s *Store) ReadSettings(includeSecrets bool) (SettingsDto, error) {
	rows, err := s.db.Query("SELECT key, value FROM settings")
	if err != nil {
		return SettingsDto{}, err
	}
	defer rows.Close()
	m := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err == nil {
			m[k] = v
		}
	}
	get := func(k, def string) string {
		if v, ok := m[k]; ok && v != "" {
			return v
		}
		return def
	}
	dto := SettingsDto{
		SiteTitle:       get("site_title", "Prism"),
		SiteDomain:      get("site_domain", "vps.ydiws.xyz"),
		PublicAccess:    get("public_access", "private"),
		DisplayCurrency: get("display_currency", "CNY"),
	}
	if includeSecrets {
		links := []QuickLink{}
		if raw := strings.TrimSpace(m["quick_links_json"]); raw != "" {
			var parsed []QuickLink
			if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
				for _, item := range parsed {
					name := strings.TrimSpace(item.Name)
					cleanURL, ok := sanitizeHTTPURL(item.URL)
					if name != "" && cleanURL != "" && ok {
						links = append(links, QuickLink{Name: name, URL: cleanURL})
					}
				}
			}
		}
		dto.QuickLinks = links
		dto.Alerts = &AlertConfig{
			Enabled:        m["alert_enabled"] == "1",
			Channel:        get("alert_channel", "telegram"),
			WebhookURL:     m["alert_webhook_url"],
			TelegramToken:  m["alert_tg_token"],
			TelegramChatID: m["alert_tg_chat_id"],
			TrafficWarnPct: parseIntDefault(m["alert_traffic_pct"], 85),
			ExpireWarnDays: parseIntDefault(m["alert_expire_days"], 7),
			NotifyOffline:  m["alert_notify_offline"] != "0",
			NotifyEdgeDown: m["alert_notify_edge"] != "0",
		}
	}
	return dto, nil
}

func (s *Store) GetSetting(key string) string {
	var val string
	if err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&val); err != nil {
		return ""
	}
	return val
}

func (s *Store) UpdateSettings(updates map[string]string) error {
	if len(updates) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare("INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)")
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()
	for k, v := range updates {
		if _, err := stmt.Exec(k, v); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

type nodeRow struct {
	id, name, tokenHash, tokenHint, region, flag, provider, tagsJSON string
	sortOrder                                                        int
	ip, ipv6, osName, arch, kernel, agentVersion, netIface, cpuModel string
	cpuCores                                                         int
	memTotal, swapTotal, diskTotal                                   int64
	lastSeenAt, uptime                                               int64
	cpuUsage, load1, load5, load15                                   float64
	memUsed, swapUsed, diskUsed                                      int64
	netRxSpeed, netTxSpeed                                           float64
	netRxTotal, netTxTotal                                           int64
	tcpConns, procCount                                              int
	containersJSON, nodeProbesJSON, sparklineJSON                    string
	trafficLimitGb                                                   float64
	trafficMode                                                      string
	trafficUnitBase, trafficResetDay                                 int
	trafficCycleKey                                                  string
	trafficRxCycle, trafficTxCycle, lastRawRx, lastRawTx             int64
	price                                                            float64
	currency, billingCycle, purchaseDate, expireDate                 string
	autoRenew                                                        int
	renewURL, notes                                                  string
	lastHistoryAt, createdAt                                         int64
	lastBootID, lastRunID                                            string
	lastSeq                                                          int64
	proxySyncConfigJSON, proxySyncStatusJSON                         string
}

const nodeSelectCols = `
	id, name, token_hash, COALESCE(token_hint,''), COALESCE(region,'HK'), COALESCE(flag,'🇭🇰'),
	COALESCE(provider,''), COALESCE(tags_json,'[]'), COALESCE(sort_order,0),
	COALESCE(ip,''), COALESCE(ipv6,''), COALESCE(os,''), COALESCE(arch,''), COALESCE(kernel,''),
	COALESCE(agent_version,''), COALESCE(net_iface,''), COALESCE(cpu_model,''), COALESCE(cpu_cores,0),
	COALESCE(mem_total,0), COALESCE(swap_total,0), COALESCE(disk_total,0),
	COALESCE(last_seen_at,0), COALESCE(uptime,0), COALESCE(cpu_usage,0),
	COALESCE(load1,0), COALESCE(load5,0), COALESCE(load15,0),
	COALESCE(mem_used,0), COALESCE(swap_used,0), COALESCE(disk_used,0),
	COALESCE(net_rx_speed,0), COALESCE(net_tx_speed,0), COALESCE(net_rx_total,0), COALESCE(net_tx_total,0),
	COALESCE(tcp_conns,0), COALESCE(proc_count,0),
	COALESCE(containers_json,'[]'), COALESCE(node_probes_json,'[]'), COALESCE(sparkline_json,'[]'),
	COALESCE(traffic_limit_gb,1000), COALESCE(traffic_mode,'both'), COALESCE(traffic_unit_base,1024),
	COALESCE(traffic_reset_day,1), COALESCE(traffic_cycle_key,''),
	COALESCE(traffic_rx_cycle,0), COALESCE(traffic_tx_cycle,0),
	COALESCE(last_raw_rx,0), COALESCE(last_raw_tx,0),
	COALESCE(price,0), COALESCE(currency,'USD'), COALESCE(billing_cycle,'monthly'),
	COALESCE(purchase_date,''), COALESCE(expire_date,''), COALESCE(auto_renew,0), COALESCE(renew_url,''), COALESCE(notes,''),
	COALESCE(last_history_at,0), created_at,
	COALESCE(last_boot_id,''), COALESCE(last_run_id,''), COALESCE(last_seq,0),
	COALESCE(proxy_sync_config_json,''), COALESCE(proxy_sync_status_json,'')`

func scanNodeRow(scanner interface{ Scan(dest ...any) error }) (nodeRow, error) {
	var r nodeRow
	err := scanner.Scan(
		&r.id, &r.name, &r.tokenHash, &r.tokenHint, &r.region, &r.flag,
		&r.provider, &r.tagsJSON, &r.sortOrder,
		&r.ip, &r.ipv6, &r.osName, &r.arch, &r.kernel,
		&r.agentVersion, &r.netIface, &r.cpuModel, &r.cpuCores,
		&r.memTotal, &r.swapTotal, &r.diskTotal,
		&r.lastSeenAt, &r.uptime, &r.cpuUsage,
		&r.load1, &r.load5, &r.load15,
		&r.memUsed, &r.swapUsed, &r.diskUsed,
		&r.netRxSpeed, &r.netTxSpeed, &r.netRxTotal, &r.netTxTotal,
		&r.tcpConns, &r.procCount,
		&r.containersJSON, &r.nodeProbesJSON, &r.sparklineJSON,
		&r.trafficLimitGb, &r.trafficMode, &r.trafficUnitBase,
		&r.trafficResetDay, &r.trafficCycleKey,
		&r.trafficRxCycle, &r.trafficTxCycle,
		&r.lastRawRx, &r.lastRawTx,
		&r.price, &r.currency, &r.billingCycle,
		&r.purchaseDate, &r.expireDate, &r.autoRenew, &r.renewURL, &r.notes,
		&r.lastHistoryAt, &r.createdAt,
		&r.lastBootID, &r.lastRunID, &r.lastSeq,
		&r.proxySyncConfigJSON, &r.proxySyncStatusJSON,
	)
	return r, err
}

func mapNodeRow(r nodeRow, serverTime int64, maskPrivate bool) NodeDto {
	online := r.lastSeenAt > 0 && serverTime-r.lastSeenAt <= onlineWindowMs
	tags := []string{}
	_ = json.Unmarshal([]byte(r.tagsJSON), &tags)
	containers := []ContainerInfo{}
	_ = json.Unmarshal([]byte(r.containersJSON), &containers)
	nodeProbes := []NodeProbeResult{}
	_ = json.Unmarshal([]byte(r.nodeProbesJSON), &nodeProbes)
	sparkline := []SparkPoint{}
	_ = json.Unmarshal([]byte(r.sparklineJSON), &sparkline)

	ip := r.ip
	ipv6 := r.ipv6
	notes := r.notes
	renewURL := r.renewURL
	price := r.price
	purchaseDate := r.purchaseDate
	expireDate := r.expireDate
	if maskPrivate {
		ip = maskIP(ip)
		ipv6 = maskIP(ipv6)
		notes = ""
		renewURL = ""
		price = 0
		purchaseDate = ""
		expireDate = ""
	}
	rxSpeed := 0.0
	txSpeed := 0.0
	if online {
		rxSpeed = r.netRxSpeed
		txSpeed = r.netTxSpeed
	}
	var proxyCfg *ProxySyncConfigDto
	var proxyStatus *ProxySyncStatusDto
	if !maskPrivate {
		if strings.TrimSpace(r.proxySyncConfigJSON) != "" {
			var c ProxySyncConfigDto
			if json.Unmarshal([]byte(r.proxySyncConfigJSON), &c) == nil && c.ConfigPath != "" {
				proxyCfg = &c
			}
		}
		if strings.TrimSpace(r.proxySyncStatusJSON) != "" {
			var st ProxySyncStatusDto
			if json.Unmarshal([]byte(r.proxySyncStatusJSON), &st) == nil && st.State != "" {
				proxyStatus = &st
			}
		}
	}
	return NodeDto{
		ID:              r.id,
		Name:            r.name,
		TokenHint:       r.tokenHint,
		Region:          r.region,
		Flag:            r.flag,
		Provider:        r.provider,
		Tags:            tags,
		SortOrder:       r.sortOrder,
		Online:          online,
		LastSeenAt:      r.lastSeenAt,
		Uptime:          r.uptime,
		IP:              ip,
		IPv6:            ipv6,
		OS:              r.osName,
		Arch:            r.arch,
		Kernel:          r.kernel,
		AgentVersion:    r.agentVersion,
		NetIface:        r.netIface,
		CPUModel:        r.cpuModel,
		CPUCores:        r.cpuCores,
		MemTotal:        r.memTotal,
		SwapTotal:       r.swapTotal,
		DiskTotal:       r.diskTotal,
		CPUUsage:        r.cpuUsage,
		Load1:           r.load1,
		Load5:           r.load5,
		Load15:          r.load15,
		MemUsed:         r.memUsed,
		SwapUsed:        r.swapUsed,
		DiskUsed:        r.diskUsed,
		NetRxSpeed:      rxSpeed,
		NetTxSpeed:      txSpeed,
		NetRxTotal:      r.netRxTotal,
		NetTxTotal:      r.netTxTotal,
		TCPConns:        r.tcpConns,
		ProcCount:       r.procCount,
		Containers:      containers,
		NodeProbes:      nodeProbes,
		Sparkline:       sparkline,
		TrafficLimitGb:  r.trafficLimitGb,
		TrafficMode:     r.trafficMode,
		TrafficUnitBase: normalizeUnitBase(r.trafficUnitBase, 1024),
		TrafficResetDay: r.trafficResetDay,
		TrafficCycleKey: r.trafficCycleKey,
		TrafficRxCycle:  r.trafficRxCycle,
		TrafficTxCycle:  r.trafficTxCycle,
		TrafficUsedByte: computeTrafficUsed(r.trafficRxCycle, r.trafficTxCycle, r.trafficMode),
		Price:           price,
		Currency:        r.currency,
		BillingCycle:    r.billingCycle,
		PurchaseDate:    purchaseDate,
		ExpireDate:      expireDate,
		AutoRenew:       r.autoRenew == 1,
		RenewURL:        renewURL,
		Notes:           notes,
		ProxySyncConfig: proxyCfg,
		ProxySyncStatus: proxyStatus,
	}
}

func (s *Store) ListNodesRaw() ([]nodeRow, error) {
	rows, err := s.db.Query("SELECT " + nodeSelectCols + " FROM nodes ORDER BY sort_order ASC, created_at ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []nodeRow
	for rows.Next() {
		r, err := scanNodeRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Store) GetNodeByID(id string) (*nodeRow, error) {
	row := s.db.QueryRow("SELECT "+nodeSelectCols+" FROM nodes WHERE id = ?", id)
	r, err := scanNodeRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) GetNodeByTokenHash(hash string) (*nodeRow, error) {
	row := s.db.QueryRow("SELECT "+nodeSelectCols+" FROM nodes WHERE token_hash = ?", hash)
	r, err := scanNodeRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) ListProbeTargets() ([]ProbeTargetDto, error) {
	rows, err := s.db.Query(`SELECT id, name, type, target, expected_status, enabled,
		COALESCE(cert_not_after, 0), COALESCE(cert_issuer, ''), COALESCE(cert_checked_at, 0), COALESCE(cert_error, '')
		FROM probe_targets ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProbeTargetDto{}
	for rows.Next() {
		var t ProbeTargetDto
		var enabled int
		if err := rows.Scan(&t.ID, &t.Name, &t.Type, &t.Target, &t.ExpectedStatus, &enabled,
			&t.CertNotAfter, &t.CertIssuer, &t.CertCheckedAt, &t.CertError); err != nil {
			return nil, err
		}
		t.Enabled = enabled == 1
		out = append(out, t)
	}
	return out, nil
}

func (s *Store) InvalidateProbeCache() {
	s.probeCacheMu.Lock()
	s.probeCacheValid = false
	s.cachedEnabledNodeProbes = nil
	s.probeCacheMu.Unlock()
}

func (s *Store) ListEnabledNodeProbes() ([]ProbeTargetDto, error) {
	s.probeCacheMu.RLock()
	if s.probeCacheValid {
		cp := make([]ProbeTargetDto, len(s.cachedEnabledNodeProbes))
		copy(cp, s.cachedEnabledNodeProbes)
		s.probeCacheMu.RUnlock()
		return cp, nil
	}
	s.probeCacheMu.RUnlock()

	rows, err := s.db.Query("SELECT id, name, type, target, expected_status FROM probe_targets WHERE enabled = 1 AND type IN ('tcp_node', 'http_node') ORDER BY created_at ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProbeTargetDto{}
	for rows.Next() {
		var t ProbeTargetDto
		t.Enabled = true
		if err := rows.Scan(&t.ID, &t.Name, &t.Type, &t.Target, &t.ExpectedStatus); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	s.probeCacheMu.Lock()
	s.cachedEnabledNodeProbes = make([]ProbeTargetDto, len(out))
	copy(s.cachedEnabledNodeProbes, out)
	s.probeCacheValid = true
	s.probeCacheMu.Unlock()
	return out, nil
}

func (s *Store) BuildBootstrap(authenticated bool) (BootstrapResponse, error) {
	now := time.Now().UnixMilli()
	settings, err := s.ReadSettings(authenticated)
	if err != nil {
		return BootstrapResponse{}, err
	}
	if settings.PublicAccess == "private" && !authenticated {
		return BootstrapResponse{
			Settings:         settings,
			Authenticated:    false,
			RequiresAuth:     true,
			ServerTime:       now,
			ServerMode:       "selfhost",
			Nodes:            []NodeDto{},
			ProbeTargets:     []ProbeTargetDto{},
			EdgeProbeHistory: map[string][]EdgeProbeRecord{},
		}, nil
	}

	rawNodes, err := s.ListNodesRaw()
	if err != nil {
		return BootstrapResponse{}, err
	}
	maskPrivate := !authenticated && settings.PublicAccess == "masked"
	nodes := make([]NodeDto, 0, len(rawNodes))
	for _, r := range rawNodes {
		dto := mapNodeRow(r, now, maskPrivate)
		s.attachForecast(&dto, now)
		nodes = append(nodes, dto)
	}

	targets, err := s.ListProbeTargets()
	if err != nil {
		return BootstrapResponse{}, err
	}

	edgeHistory := map[string][]EdgeProbeRecord{}
	rows, err := s.db.Query(
		"SELECT target_id, ts, ok, status_code, latency_ms, COALESCE(error,'') FROM edge_probe_history WHERE ts >= ? ORDER BY ts ASC",
		now-24*3600_000,
	)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var tid, errStr string
			var ts, lat int64
			var okInt, code int
			if err := rows.Scan(&tid, &ts, &okInt, &code, &lat, &errStr); err == nil {
				edgeHistory[tid] = append(edgeHistory[tid], EdgeProbeRecord{
					Ts:         ts,
					OK:         okInt == 1,
					StatusCode: code,
					LatencyMs:  lat,
					Error:      errStr,
				})
			}
		}
	}
	for k, arr := range edgeHistory {
		if len(arr) > 48 {
			edgeHistory[k] = arr[len(arr)-48:]
		}
	}

	return BootstrapResponse{
		Settings:         settings,
		Authenticated:    authenticated,
		ServerTime:       now,
		ServerMode:       "selfhost",
		Nodes:            nodes,
		ProbeTargets:     targets,
		EdgeProbeHistory: edgeHistory,
	}, nil
}

func summarizeProbes(probes []NodeProbeResult) *ProbeSummary {
	if len(probes) == 0 {
		return nil
	}
	type agg struct {
		sumMs   float64
		okCnt   int
		sumLoss float64
		total   int
	}
	ct, cu, cm := &agg{}, &agg{}, &agg{}
	for _, p := range probes {
		comb := strings.ToLower(p.Name + " " + p.Target)
		var bucket *agg
		switch {
		case strings.Contains(comb, "电信") || strings.Contains(comb, "-ct-"):
			bucket = ct
		case strings.Contains(comb, "联通") || strings.Contains(comb, "-cu-"):
			bucket = cu
		case strings.Contains(comb, "移动") || strings.Contains(comb, "-cm-"):
			bucket = cm
		default:
			continue
		}
		bucket.total++
		bucket.sumLoss += p.LossPct
		if p.OK {
			bucket.okCnt++
			bucket.sumMs += p.LatencyMs
		}
	}
	round1 := func(v float64) *float64 {
		r := math.Round(v*10) / 10
		return &r
	}
	out := &ProbeSummary{}
	hasAny := false
	if ct.total > 0 {
		hasAny = true
		out.CTLoss = round1(ct.sumLoss / float64(ct.total))
		if ct.okCnt > 0 {
			out.CTMs = round1(ct.sumMs / float64(ct.okCnt))
		}
	}
	if cu.total > 0 {
		hasAny = true
		out.CULoss = round1(cu.sumLoss / float64(cu.total))
		if cu.okCnt > 0 {
			out.CUMs = round1(cu.sumMs / float64(cu.okCnt))
		}
	}
	if cm.total > 0 {
		hasAny = true
		out.CMLoss = round1(cm.sumLoss / float64(cm.total))
		if cm.okCnt > 0 {
			out.CMMs = round1(cm.sumMs / float64(cm.okCnt))
		}
	}
	if !hasAny {
		return nil
	}
	return out
}

func (s *Store) GetNodeHistory(nodeID, rangeKey string) ([]HistoryPoint, error) {
	windowMs := int64(3600_000)
	switch rangeKey {
	case "6h":
		windowMs = 6 * 3600_000
	case "24h":
		windowMs = 24 * 3600_000
	case "7d":
		windowMs = 7 * 24 * 3600_000
	case "30d":
		windowMs = 30 * 24 * 3600_000
	}
	cutoff := time.Now().UnixMilli() - windowMs
	rows, err := s.db.Query(
		`SELECT ts, cpu, mem_pct, swap_pct, disk_pct, load1, rx_speed, tx_speed, COALESCE(probes_json,'{}')
		 FROM metrics_history WHERE node_id = ? AND ts >= ? ORDER BY ts ASC`,
		nodeID, cutoff,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var all []HistoryPoint
	for rows.Next() {
		var p HistoryPoint
		var probesRaw string
		if err := rows.Scan(&p.Ts, &p.CPU, &p.MemPct, &p.SwapPct, &p.DiskPct, &p.Load1, &p.RxSpeed, &p.TxSpeed, &probesRaw); err != nil {
			return nil, err
		}
		if probesRaw != "" && probesRaw != "{}" {
			var ps ProbeSummary
			if err := json.Unmarshal([]byte(probesRaw), &ps); err == nil {
				if ps.CTMs != nil || ps.CUMs != nil || ps.CMMs != nil || ps.CTLoss != nil || ps.CULoss != nil || ps.CMLoss != nil {
					p.Probes = &ps
				}
			}
		}
		all = append(all, p)
	}

	const maxPoints = 200
	if len(all) <= maxPoints {
		if all == nil {
			return []HistoryPoint{}, nil
		}
		return all, nil
	}
	sampled := make([]HistoryPoint, 0, maxPoints)
	step := float64(len(all)-1) / float64(maxPoints-1)
	for i := 0; i < maxPoints; i++ {
		idx := int(math.Round(float64(i) * step))
		if idx >= len(all) {
			idx = len(all) - 1
		}
		sampled = append(sampled, all[idx])
	}
	return sampled, nil
}

// isStaleOutOfOrderReport detects a delayed HTTP report arriving after a newer report has already
// been committed (for example, when a stalled TCP connection flushes concurrently with a retry):
//  1. Exact per-process sequence check when RunID matches;
//  2. Exact kernel boot session check when BootID matches;
//  3. Server-clock uptime bound for older agents: both nowMs and lastSeenAt come from this server's
//     clock, so if the OS had genuinely rebooted since lastSeenAt, its new uptime could not exceed elapsedSec + 3s.
func isStaleOutOfOrderReport(payload AgentReportPayload, node *nodeRow, nowMs int64) bool {
	if payload.RunID != "" && payload.RunID == node.lastRunID && payload.Seq > 0 && node.lastSeq > 0 {
		return payload.Seq <= node.lastSeq
	}
	if node.lastSeenAt <= 0 || node.uptime <= 0 || payload.Uptime <= 0 {
		return false
	}
	if payload.BootID != "" && node.lastBootID != "" && payload.BootID == node.lastBootID {
		return payload.Uptime < node.uptime
	}
	if payload.Uptime >= node.uptime {
		return false
	}
	elapsedSec := (nowMs - node.lastSeenAt) / 1000
	if elapsedSec < 0 {
		elapsedSec = 0
	}
	return payload.Uptime > elapsedSec+3
}

// computeCounterDelta computes (delta, nextLastRaw) for a cumulative NIC byte counter.
// When raw < lastRaw, it separates genuine OS reboots / NIC resets from out-of-order reports
// or transient zero reads so historical cumulative bytes are never double-counted as a spike.
func computeCounterDelta(raw, lastRaw, payloadUptime, prevUptime, elapsedSec int64, bootID, prevBootID string) (int64, int64) {
	if raw >= lastRaw {
		return raw - lastRaw, raw
	}
	if elapsedSec < 0 {
		elapsedSec = 0
	}
	// Transient failed counter read (0 while uptime did not reset): keep high-water mark.
	if raw == 0 && prevUptime > 0 && payloadUptime >= prevUptime {
		return 0, lastRaw
	}

	const maxLineRateBytesPerSec = int64(1_250_000_000) // 10 Gbps physical safety ceiling
	var rebooted bool
	if bootID != "" && prevBootID != "" {
		rebooted = bootID != prevBootID
	} else {
		rebooted = prevUptime > 0 && payloadUptime > 0 && payloadUptime <= elapsedSec+5 &&
			(payloadUptime < prevUptime || elapsedSec >= prevUptime)
	}
	if rebooted {
		maxSinceBoot := (payloadUptime + 10) * maxLineRateBytesPerSec
		if maxSinceBoot < 1<<30 {
			maxSinceBoot = 1 << 30
		}
		if raw <= maxSinceBoot {
			return raw, raw
		}
		return 0, raw
	}

	// Same boot session (no OS reboot): if raw is still close to lastRaw (e.g. two v1.1.0 reports
	// sent within the same 1s uptime tick arriving out of order), ignore and keep lastRaw.
	if raw > lastRaw/2 && lastRaw-raw < 10<<30 {
		return 0, lastRaw
	}

	// Interface recreated or switched mid-boot without OS reboot: re-baseline to raw, counting raw
	// only if it could plausibly have accrued since lastSeenAt.
	maxSinceLastSeen := (elapsedSec + 10) * (maxLineRateBytesPerSec / 10) // 1 Gbps
	if maxSinceLastSeen < 256<<20 {
		maxSinceLastSeen = 256 << 20
	}
	if raw <= maxSinceLastSeen {
		return raw, raw
	}
	return 0, raw
}

func (s *Store) HandleAgentReportByToken(tokenHash string, payload AgentReportPayload, remoteIP string) (bool, error) {
	found, _, err := s.handleAgentReportAtWithNode(tokenHash, "", payload, remoteIP, time.Now().UnixMilli())
	return found, err
}

func (s *Store) HandleAgentReportByTokenWithNode(tokenHash string, payload AgentReportPayload, remoteIP string) (*nodeRow, error) {
	found, node, err := s.handleAgentReportAtWithNode(tokenHash, "", payload, remoteIP, time.Now().UnixMilli())
	if err != nil || !found {
		return nil, err
	}
	return node, nil
}

func (s *Store) HandleAgentReport(node *nodeRow, payload AgentReportPayload, remoteIP string) error {
	_, _, err := s.handleAgentReportAtWithNode("", node.id, payload, remoteIP, time.Now().UnixMilli())
	return err
}

func (s *Store) handleAgentReportAt(tokenHash, nodeID string, payload AgentReportPayload, remoteIP string, now int64) (bool, error) {
	found, _, err := s.handleAgentReportAtWithNode(tokenHash, nodeID, payload, remoteIP, now)
	return found, err
}

func (s *Store) handleAgentReportAtWithNode(tokenHash, nodeID string, payload AgentReportPayload, remoteIP string, now int64) (bool, *nodeRow, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, nil, err
	}
	var row *sql.Row
	if tokenHash != "" {
		row = tx.QueryRow("SELECT "+nodeSelectCols+" FROM nodes WHERE token_hash = ?", tokenHash)
	} else {
		row = tx.QueryRow("SELECT "+nodeSelectCols+" FROM nodes WHERE id = ?", nodeID)
	}
	loaded, err := scanNodeRow(row)
	if err == sql.ErrNoRows {
		_ = tx.Rollback()
		return false, nil, nil
	}
	if err != nil {
		_ = tx.Rollback()
		return false, nil, err
	}
	node := &loaded

	if isStaleOutOfOrderReport(payload, node, now) {
		_ = tx.Rollback()
		return true, node, nil
	}

	cycleKey := computeCycleKey(now, node.trafficResetDay)
	rawRx := payload.NetRxTotal
	if rawRx < 0 {
		rawRx = 0
	}
	rawTx := payload.NetTxTotal
	if rawTx < 0 {
		rawTx = 0
	}

	rxCycle := node.trafficRxCycle
	txCycle := node.trafficTxCycle
	nextLastRawRx := rawRx
	nextLastRawTx := rawTx
	// Bytes counted since the previous report; also booked per calendar day for the traffic forecast.
	var deltaRx, deltaTx int64
	if node.trafficCycleKey != cycleKey {
		rxCycle = 0
		txCycle = 0
	} else if node.lastSeenAt > 0 {
		elapsedSec := (now - node.lastSeenAt) / 1000
		deltaRx, nextLastRawRx = computeCounterDelta(rawRx, node.lastRawRx, payload.Uptime, node.uptime, elapsedSec, payload.BootID, node.lastBootID)
		deltaTx, nextLastRawTx = computeCounterDelta(rawTx, node.lastRawTx, payload.Uptime, node.uptime, elapsedSec, payload.BootID, node.lastBootID)
		rxCycle += deltaRx
		txCycle += deltaTx
	}

	spark := []SparkPoint{}
	_ = json.Unmarshal([]byte(node.sparklineJSON), &spark)
	cpuVal := math.Round(payload.CPUUsage*10) / 10
	rxSpeed := math.Max(0, payload.NetRxSpeed)
	txSpeed := math.Max(0, payload.NetTxSpeed)
	// Append to sparkline at most once every 10s so 2s heartbeats still span ~4 minutes
	shouldPushSpark := len(spark) == 0
	if !shouldPushSpark {
		if lastTs, ok := spark[len(spark)-1][0].(float64); !ok || now-int64(lastTs) >= 10_000 {
			shouldPushSpark = true
		}
	}
	if shouldPushSpark {
		spark = append(spark, SparkPoint{now, cpuVal, math.Round(rxSpeed), math.Round(txSpeed)})
		if len(spark) > 24 {
			spark = spark[len(spark)-24:]
		}
	}

	memTotal := payload.MemTotal
	if memTotal == 0 {
		memTotal = node.memTotal
	}
	swapTotal := payload.SwapTotal
	if swapTotal == 0 {
		swapTotal = node.swapTotal
	}
	diskTotal := payload.DiskTotal
	if diskTotal == 0 {
		diskTotal = node.diskTotal
	}
	clientIP := payload.IP
	if clientIP == "" {
		clientIP = remoteIP
	}
	if clientIP == "" {
		clientIP = node.ip
	}
	osName := payload.OS
	if osName == "" {
		osName = node.osName
	}
	arch := payload.Arch
	if arch == "" {
		arch = node.arch
	}
	kernel := payload.Kernel
	if kernel == "" {
		kernel = node.kernel
	}
	agentVer := payload.AgentVersion
	if agentVer == "" {
		agentVer = node.agentVersion
	}
	netIface := payload.NetIface
	if netIface == "" {
		netIface = node.netIface
	}
	cpuModel := payload.CPUModel
	if cpuModel == "" {
		cpuModel = node.cpuModel
	}
	cpuCores := payload.CPUCores
	if cpuCores == 0 {
		cpuCores = node.cpuCores
	}
	ipv6 := payload.IPv6
	if ipv6 == "" {
		ipv6 = node.ipv6
	}

	containersJSON, _ := json.Marshal(payload.Containers)
	if payload.Containers == nil {
		containersJSON = []byte("[]")
	}
	// Preserve previous probes if the fast 2s tick didn't include a probe list yet
	probesForSave := payload.Probes
	var probesJSON []byte
	if len(probesForSave) > 0 {
		probesJSON, _ = json.Marshal(probesForSave)
	} else {
		probesJSON = []byte(node.nodeProbesJSON)
		if len(probesJSON) == 0 {
			probesJSON = []byte("[]")
		}
		_ = json.Unmarshal(probesJSON, &probesForSave)
	}
	sparkJSON, _ := json.Marshal(spark)

	shouldInsertHistory := now-node.lastHistoryAt >= historyIntervalMs
	newLastHistoryAt := node.lastHistoryAt
	if shouldInsertHistory {
		newLastHistoryAt = now
	}

	bootID := payload.BootID
	if bootID == "" {
		bootID = node.lastBootID
	}
	runID := payload.RunID
	if runID == "" {
		runID = node.lastRunID
	}
	seq := payload.Seq
	if seq == 0 && payload.RunID == "" {
		seq = node.lastSeq
	}

	proxyStatusJSON := node.proxySyncStatusJSON
	if payload.ProxySyncStatus != nil {
		if b, err := json.Marshal(payload.ProxySyncStatus); err == nil {
			proxyStatusJSON = string(b)
		}
	}

	_, err = tx.Exec(
		`UPDATE nodes SET
			ip=?, ipv6=?, os=?, arch=?, kernel=?, agent_version=?, net_iface=?, cpu_model=?, cpu_cores=?,
			mem_total=?, swap_total=?, disk_total=?,
			last_seen_at=?, uptime=?, cpu_usage=?, load1=?, load5=?, load15=?,
			mem_used=?, swap_used=?, disk_used=?,
			net_rx_speed=?, net_tx_speed=?, net_rx_total=?, net_tx_total=?,
			tcp_conns=?, proc_count=?,
			containers_json=?, node_probes_json=?, sparkline_json=?,
			traffic_cycle_key=?, traffic_rx_cycle=?, traffic_tx_cycle=?,
			last_raw_rx=?, last_raw_tx=?, last_history_at=?,
			last_boot_id=?, last_run_id=?, last_seq=?, proxy_sync_status_json=?
		WHERE id = ?`,
		clientIP, ipv6, osName, arch, kernel, agentVer, netIface, cpuModel, cpuCores,
		memTotal, swapTotal, diskTotal,
		now, payload.Uptime, cpuVal,
		math.Round(payload.Load1*100)/100, math.Round(payload.Load5*100)/100, math.Round(payload.Load15*100)/100,
		payload.MemUsed, payload.SwapUsed, payload.DiskUsed,
		rxSpeed, txSpeed, nextLastRawRx, nextLastRawTx,
		payload.TCPConns, payload.ProcCount,
		string(containersJSON), string(probesJSON), string(sparkJSON),
		cycleKey, rxCycle, txCycle,
		nextLastRawRx, nextLastRawTx, newLastHistoryAt,
		bootID, runID, seq, proxyStatusJSON,
		node.id,
	)
	if err != nil {
		_ = tx.Rollback()
		return false, nil, err
	}

	if deltaRx > 0 || deltaTx > 0 {
		if _, err = tx.Exec(
			`INSERT INTO traffic_daily (node_id, day, rx_bytes, tx_bytes) VALUES (?, ?, ?, ?)
			 ON CONFLICT(node_id, day) DO UPDATE SET
				rx_bytes = rx_bytes + excluded.rx_bytes,
				tx_bytes = tx_bytes + excluded.tx_bytes`,
			node.id, dayKeyCST(now), deltaRx, deltaTx,
		); err != nil {
			_ = tx.Rollback()
			return false, nil, err
		}
	}

	if shouldInsertHistory {
		memPct := 0.0
		if memTotal > 0 {
			memPct = math.Round((float64(payload.MemUsed)/float64(memTotal))*1000) / 10
		}
		swapPct := 0.0
		if swapTotal > 0 {
			swapPct = math.Round((float64(payload.SwapUsed)/float64(swapTotal))*1000) / 10
		}
		diskPct := 0.0
		if diskTotal > 0 {
			diskPct = math.Round((float64(payload.DiskUsed)/float64(diskTotal))*1000) / 10
		}
		summaryBytes := []byte("{}")
		if summary := summarizeProbes(probesForSave); summary != nil {
			summaryBytes, _ = json.Marshal(summary)
		}
		_, err = tx.Exec(
			`INSERT INTO metrics_history (node_id, ts, cpu, mem_pct, swap_pct, disk_pct, load1, rx_speed, tx_speed, probes_json)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			node.id, now, cpuVal, memPct, swapPct, diskPct,
			math.Round(payload.Load1*100)/100, rxSpeed, txSpeed, string(summaryBytes),
		)
		if err != nil {
			_ = tx.Rollback()
			return false, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, nil, err
	}
	return true, node, nil
}

func (s *Store) PruneOldHistory() error {
	return s.pruneOldHistoryAt(time.Now())
}

func (s *Store) pruneOldHistoryAt(nowTime time.Time) error {
	now := nowTime.UnixMilli()
	metricsCutoff := now - 30*24*3600_000
	edgeCutoff := now - 14*24*3600_000
	auditCutoff := now - 180*24*3600_000
	batchesCutoff := now - 24*3600_000

	cstNow := nowTime.In(cstLocation)
	dailyCutoffKey := cstNow.AddDate(0, 0, -180).Format("2006-01-02")
	firstOfMonth := time.Date(cstNow.Year(), cstNow.Month(), 1, 0, 0, 0, 0, cstLocation)
	monthlyCutoffKey := firstOfMonth.AddDate(0, -18, 0).Format("2006-01")

	if _, err := s.db.Exec("DELETE FROM metrics_history WHERE ts < ?", metricsCutoff); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM edge_probe_history WHERE ts < ?", edgeCutoff); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM member_audit_logs WHERE created_at < ?", auditCutoff); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM member_traffic_daily WHERE day_key < ?", dailyCutoffKey); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM member_traffic_monthly WHERE cycle_key < ?", monthlyCutoffKey); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM member_traffic_batches WHERE created_at < ?", batchesCutoff); err != nil {
		return err
	}
	s.pruneInsights(now)
	_, _ = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	return nil
}
