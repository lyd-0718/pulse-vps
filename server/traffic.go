package main

import (
	"database/sql"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	bytesPerGiB                   = int64(1024 * 1024 * 1024)
	defaultMemberQuotaGB          = 500.0
	defaultStatsListen            = "127.0.0.1:10085"
	workerUsageSyncMinDeltaBytes  = bytesPerGiB
	workerUsageSyncMinInterval    = 30 * time.Minute
	maxTrafficBatchUserDeltaBytes = 100 * bytesPerGiB
)

var cstLocation = time.FixedZone("CST", 8*3600)

// trafficCycleKey returns the Beijing-time (UTC+8) monthly billing cycle key ("YYYY-MM"),
// resetting on the 1st of every calendar month at 00:00 CST.
func trafficCycleKey(now time.Time) string {
	return now.In(cstLocation).Format("2006-01")
}

// trafficDayKey returns the Beijing-time (UTC+8) calendar date ("YYYY-MM-DD").
func trafficDayKey(now time.Time) string {
	return now.In(cstLocation).Format("2006-01-02")
}

// nextTrafficResetUnix returns the Unix timestamp (seconds) of the next monthly reset
// (1st of next month at 00:00:00 UTC+8).
func nextTrafficResetUnix(now time.Time) int64 {
	loc := now.In(cstLocation)
	return time.Date(loc.Year(), loc.Month()+1, 1, 0, 0, 0, 0, cstLocation).Unix()
}

func validateMemberQuotaGB(v float64) (float64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	if v == -1 {
		return -1, true
	}
	if v == 0 {
		return 0, true
	}
	if v >= 1 && v <= 100000 {
		return math.Round(v*100) / 100, true
	}
	return 0, false
}

func validateDefaultQuotaGB(v float64) (float64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	if v == 0 {
		return 0, true
	}
	if v >= 1 && v <= 100000 {
		return math.Round(v*100) / 100, true
	}
	return 0, false
}

// ResolveEffectiveQuotaGB resolves a member's quota_gb against the global default:
//   - memberQuotaGB < 0  -> inherit global default (which may be 0 = unlimited or > 0)
//   - memberQuotaGB == 0 -> unlimited
//   - memberQuotaGB > 0  -> custom monthly limit in GB
func ResolveEffectiveQuotaGB(memberQuotaGB, defaultQuotaGB float64) float64 {
	if memberQuotaGB < 0 {
		if defaultQuotaGB < 0 {
			return defaultMemberQuotaGB
		}
		return defaultQuotaGB
	}
	return memberQuotaGB
}

// QuotaGBToBytes converts a monthly quota in GB into GiB-based bytes (0 means unlimited).
func QuotaGBToBytes(gb float64) int64 {
	if gb <= 0 || math.IsNaN(gb) || math.IsInf(gb, 0) {
		return 0
	}
	v := math.Round(gb * float64(bytesPerGiB))
	if v >= float64(math.MaxInt64) {
		return math.MaxInt64
	}
	return int64(v)
}

// satAddInt64 adds two non-negative int64 values, saturating at math.MaxInt64 instead of overflowing.
func satAddInt64(a, b int64) int64 {
	if a < 0 {
		a = 0
	}
	if b < 0 {
		b = 0
	}
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func satAddAllInt64(vals ...int64) int64 {
	var sum int64
	for _, v := range vals {
		sum = satAddInt64(sum, v)
	}
	return sum
}

// clampTrafficDelta bounds a single-node single-batch per-user delta so neither individual fields
// nor their sum can exceed capBytes (preventing overflow wraparound or single-batch quota nuking).
func clampTrafficDelta(su, sd, ru, rd, capBytes int64) (int64, int64, int64, int64, bool) {
	su = maxInt64(0, su)
	sd = maxInt64(0, sd)
	ru = maxInt64(0, ru)
	rd = maxInt64(0, rd)
	if capBytes <= 0 {
		return 0, 0, 0, 0, su > 0 || sd > 0 || ru > 0 || rd > 0
	}
	if satAddAllInt64(su, sd, ru, rd) <= capBytes {
		return su, sd, ru, rd, false
	}
	if su > capBytes {
		su = capBytes
	}
	if sd > capBytes {
		sd = capBytes
	}
	if ru > capBytes {
		ru = capBytes
	}
	if rd > capBytes {
		rd = capBytes
	}
	sum := su + sd + ru + rd
	if sum > capBytes {
		scale := float64(capBytes) / float64(sum)
		su = int64(float64(su) * scale)
		sd = int64(float64(sd) * scale)
		ru = int64(float64(ru) * scale)
		rd = int64(float64(rd) * scale)
		if excess := (su + sd + ru + rd) - capBytes; excess > 0 {
			for _, ptr := range []*int64{&sd, &su, &rd, &ru} {
				if excess <= 0 {
					break
				}
				if *ptr >= excess {
					*ptr -= excess
					excess = 0
				} else {
					excess -= *ptr
					*ptr = 0
				}
			}
		}
	}
	return su, sd, ru, rd, true
}

func (s *Store) DefaultMemberQuotaGB() float64 {
	raw := strings.TrimSpace(s.GetSetting("default_member_quota_gb"))
	if raw == "" {
		return defaultMemberQuotaGB
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return defaultMemberQuotaGB
	}
	return v
}

func (s *Store) QuotaEnforceEnabled() bool {
	return s.GetSetting("quota_enforce_enabled") == "1"
}

type memberTrafficRaw struct {
	StdUp     int64
	StdDown   int64
	ResUp     int64
	ResDown   int64
	UpdatedAt int64
	Unlimited bool
}

func (r memberTrafficRaw) TotalBytes() int64 {
	return satAddAllInt64(r.StdUp, r.StdDown, r.ResUp, r.ResDown)
}

func (s *Store) LoadCycleTrafficMap(cycleKey string) (map[string]memberTrafficRaw, error) {
	defaultQuotaGB := s.DefaultMemberQuotaGB()
	rows, err := s.db.Query(
		`SELECT t.member_id, t.std_up, t.std_down, t.res_up, t.res_down, t.updated_at, COALESCE(m.quota_gb, -1)
		 FROM member_traffic_monthly t
		 INNER JOIN members m ON m.id = t.member_id
		 WHERE t.cycle_key = ?`,
		cycleKey,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]memberTrafficRaw)
	for rows.Next() {
		var memberID string
		var rec memberTrafficRaw
		var memberQuotaGB float64
		if err := rows.Scan(&memberID, &rec.StdUp, &rec.StdDown, &rec.ResUp, &rec.ResDown, &rec.UpdatedAt, &memberQuotaGB); err != nil {
			return nil, err
		}
		rec.Unlimited = ResolveEffectiveQuotaGB(memberQuotaGB, defaultQuotaGB) <= 0
		out[memberID] = rec
	}
	return out, nil
}

func buildMemberTrafficDto(memberQuotaGB float64, raw memberTrafficRaw, cycleKey string, resetAt int64, defaultQuotaGB float64, enforce bool) *MemberTrafficDto {
	effGB := ResolveEffectiveQuotaGB(memberQuotaGB, defaultQuotaGB)
	quotaBytes := QuotaGBToBytes(effGB)
	usedBytes := raw.TotalBytes()

	remaining := int64(-1)
	usagePct := 0.0
	exceeded := false
	if quotaBytes > 0 {
		if usedBytes >= quotaBytes {
			remaining = 0
			exceeded = true
		} else {
			remaining = quotaBytes - usedBytes
		}
		usagePct = math.Round((float64(usedBytes)/float64(quotaBytes))*10000) / 100
	}

	return &MemberTrafficDto{
		CycleKey:         cycleKey,
		ResetAt:          resetAt,
		QuotaGb:          memberQuotaGB,
		EffectiveQuotaGb: effGB,
		QuotaBytes:       quotaBytes,
		StdUp:            raw.StdUp,
		StdDown:          raw.StdDown,
		ResUp:            raw.ResUp,
		ResDown:          raw.ResDown,
		UsedBytes:        usedBytes,
		RemainingBytes:   remaining,
		UsagePct:         usagePct,
		Exceeded:         exceeded,
		Enforced:         exceeded && enforce,
		UpdatedAt:        raw.UpdatedAt,
	}
}

func (s *Store) LoadMemberTrafficDto(m memberRow, now time.Time) (*MemberTrafficDto, error) {
	cycleKey := trafficCycleKey(now)
	var raw memberTrafficRaw
	err := s.db.QueryRow(
		`SELECT std_up, std_down, res_up, res_down, updated_at
		 FROM member_traffic_monthly WHERE member_id = ? AND cycle_key = ?`,
		m.id, cycleKey,
	).Scan(&raw.StdUp, &raw.StdDown, &raw.ResUp, &raw.ResDown, &raw.UpdatedAt)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	return buildMemberTrafficDto(
		m.quotaGb,
		raw,
		cycleKey,
		nextTrafficResetUnix(now),
		s.DefaultMemberQuotaGB(),
		s.QuotaEnforceEnabled(),
	), nil
}

func (s *Store) LoadMemberTrafficHistory(memberID string, dailyLimit int) ([]MemberTrafficMonthlyRow, []MemberTrafficDailyRow, error) {
	if dailyLimit <= 0 {
		dailyLimit = 31
	}
	if dailyLimit > 90 {
		dailyLimit = 90
	}

	mRows, err := s.db.Query(
		`SELECT cycle_key, std_up, std_down, res_up, res_down, updated_at
		 FROM member_traffic_monthly WHERE member_id = ? ORDER BY cycle_key DESC LIMIT 12`,
		memberID,
	)
	if err != nil {
		return nil, nil, err
	}
	defer mRows.Close()
	monthly := make([]MemberTrafficMonthlyRow, 0)
	for mRows.Next() {
		var r MemberTrafficMonthlyRow
		if err := mRows.Scan(&r.CycleKey, &r.StdUp, &r.StdDown, &r.ResUp, &r.ResDown, &r.UpdatedAt); err != nil {
			return nil, nil, err
		}
		r.UsedBytes = satAddAllInt64(r.StdUp, r.StdDown, r.ResUp, r.ResDown)
		monthly = append(monthly, r)
	}

	dRows, err := s.db.Query(
		`SELECT day_key, std_bytes, res_bytes
		 FROM member_traffic_daily WHERE member_id = ? ORDER BY day_key DESC LIMIT ?`,
		memberID, dailyLimit,
	)
	if err != nil {
		return nil, nil, err
	}
	defer dRows.Close()
	daily := make([]MemberTrafficDailyRow, 0)
	for dRows.Next() {
		var r MemberTrafficDailyRow
		if err := dRows.Scan(&r.DayKey, &r.StdBytes, &r.ResBytes); err != nil {
			return nil, nil, err
		}
		r.UsedBytes = satAddInt64(r.StdBytes, r.ResBytes)
		daily = append(daily, r)
	}
	return monthly, daily, nil
}

func (s *Store) ResetMemberCurrentMonthTraffic(memberID string, now time.Time) (string, error) {
	cycleKey := trafficCycleKey(now)
	nowMs := now.UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return cycleKey, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err := tx.Exec(
		`INSERT INTO member_traffic_monthly (member_id, cycle_key, std_up, std_down, res_up, res_down, updated_at)
		 VALUES (?, ?, 0, 0, 0, 0, ?)
		 ON CONFLICT(member_id, cycle_key) DO UPDATE SET
			std_up = 0, std_down = 0, res_up = 0, res_down = 0, updated_at = excluded.updated_at`,
		memberID, cycleKey, nowMs,
	); err != nil {
		return cycleKey, err
	}
	if _, err := tx.Exec(
		`DELETE FROM member_traffic_daily WHERE member_id = ? AND day_key LIKE ?`,
		memberID, cycleKey+"-%",
	); err != nil {
		return cycleKey, err
	}
	if err := tx.Commit(); err != nil {
		return cycleKey, err
	}
	tx = nil
	return cycleKey, nil
}

// IngestUserTrafficBatch atomically deduplicates a node's per-user traffic batch and
// increments member_traffic_monthly and member_traffic_daily.
// Duplicate (node_id, batch_id) deliveries are safely ignored as idempotent no-ops.
func (s *Store) IngestUserTrafficBatch(nodeID string, batch *UserTrafficBatch, now time.Time) ([]string, int64, error) {
	if batch == nil || strings.TrimSpace(batch.BatchID) == "" {
		return nil, 0, nil
	}

	// Choose accounting timestamp: honor batch.CapturedAt when within reasonable bounds
	// so retries right across midnight on the 1st credit the cycle when traffic occurred.
	ts := now
	if batch.CapturedAt > 0 {
		cand := time.UnixMilli(batch.CapturedAt)
		diff := now.Sub(cand)
		if diff >= -5*time.Minute && diff <= 24*time.Hour {
			ts = cand
		}
	}
	cycleKey := trafficCycleKey(ts)
	dayKey := trafficDayKey(ts)
	curCycleKey := trafficCycleKey(now)
	nowMs := now.UnixMilli()

	defaultQuotaGB := s.DefaultMemberQuotaGB()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	res, err := tx.Exec(
		`INSERT OR IGNORE INTO member_traffic_batches (node_id, batch_id, created_at) VALUES (?, ?, ?)`,
		nodeID, strings.TrimSpace(batch.BatchID), nowMs,
	)
	if err != nil {
		return nil, 0, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return nil, 0, err
	}
	if affected == 0 {
		// Duplicate retry of an already-applied batch: idempotent no-op.
		if err := tx.Commit(); err != nil {
			return nil, 0, err
		}
		tx = nil
		return nil, 0, nil
	}

	if len(batch.Entries) == 0 {
		_, _ = tx.Exec(`DELETE FROM member_traffic_batches WHERE created_at < ?`, nowMs-24*3600*1000)
		if err := tx.Commit(); err != nil {
			return nil, 0, err
		}
		tx = nil
		return nil, 0, nil
	}

	type memberRef struct {
		id        string
		proxyUser string
		quotaGb   float64
	}
	byProxyUser := make(map[string]memberRef)
	mRows, err := tx.Query(`SELECT id, COALESCE(proxy_user,''), COALESCE(quota_gb, -1) FROM members WHERE proxy_user != ''`)
	if err != nil {
		return nil, 0, err
	}
	for mRows.Next() {
		var id, pu string
		var q float64
		if err := mRows.Scan(&id, &pu, &q); err != nil {
			mRows.Close()
			return nil, 0, err
		}
		byProxyUser[pu] = memberRef{id: id, proxyUser: pu, quotaGb: q}
	}
	mRows.Close()

	type aggDelta struct {
		ref     memberRef
		stdUp   int64
		stdDown int64
		resUp   int64
		resDown int64
	}
	perMember := make(map[string]*aggDelta)
	for _, entry := range batch.Entries {
		pu := strings.TrimSpace(entry.ProxyUser)
		ref, ok := byProxyUser[pu]
		if !ok {
			continue
		}
		su := maxInt64(0, entry.StdUp)
		sd := maxInt64(0, entry.StdDown)
		ru := maxInt64(0, entry.ResUp)
		rd := maxInt64(0, entry.ResDown)
		if su == 0 && sd == 0 && ru == 0 && rd == 0 {
			continue
		}
		agg := perMember[ref.id]
		if agg == nil {
			agg = &aggDelta{ref: ref}
			perMember[ref.id] = agg
		}
		agg.stdUp = satAddInt64(agg.stdUp, su)
		agg.stdDown = satAddInt64(agg.stdDown, sd)
		agg.resUp = satAddInt64(agg.resUp, ru)
		agg.resDown = satAddInt64(agg.resDown, rd)
	}

	var newlyExceeded []string
	var totalAdded int64

	for memberID, agg := range perMember {
		rawTotal := satAddAllInt64(agg.stdUp, agg.stdDown, agg.resUp, agg.resDown)
		var clamped bool
		agg.stdUp, agg.stdDown, agg.resUp, agg.resDown, clamped = clampTrafficDelta(
			agg.stdUp, agg.stdDown, agg.resUp, agg.resDown, maxTrafficBatchUserDeltaBytes,
		)
		if clamped {
			log.Printf("traffic batch clamped (node=%s batch=%s member=%s proxyUser=%s rawTotal=%d cap=%d)",
				nodeID, strings.TrimSpace(batch.BatchID), memberID, agg.ref.proxyUser, rawTotal, maxTrafficBatchUserDeltaBytes)
		}
		if agg.stdUp == 0 && agg.stdDown == 0 && agg.resUp == 0 && agg.resDown == 0 {
			continue
		}

		var prevRow memberTrafficRaw
		err := tx.QueryRow(
			`SELECT std_up, std_down, res_up, res_down FROM member_traffic_monthly WHERE member_id = ? AND cycle_key = ?`,
			memberID, cycleKey,
		).Scan(&prevRow.StdUp, &prevRow.StdDown, &prevRow.ResUp, &prevRow.ResDown)
		if err != nil && err != sql.ErrNoRows {
			return nil, 0, err
		}
		prevUsed := prevRow.TotalBytes()

		if _, err := tx.Exec(
			`INSERT INTO member_traffic_monthly (member_id, cycle_key, std_up, std_down, res_up, res_down, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(member_id, cycle_key) DO UPDATE SET
				std_up = CASE WHEN MAX(0, std_up) > 9223372036854775807 - excluded.std_up THEN 9223372036854775807 ELSE MAX(0, std_up) + excluded.std_up END,
				std_down = CASE WHEN MAX(0, std_down) > 9223372036854775807 - excluded.std_down THEN 9223372036854775807 ELSE MAX(0, std_down) + excluded.std_down END,
				res_up = CASE WHEN MAX(0, res_up) > 9223372036854775807 - excluded.res_up THEN 9223372036854775807 ELSE MAX(0, res_up) + excluded.res_up END,
				res_down = CASE WHEN MAX(0, res_down) > 9223372036854775807 - excluded.res_down THEN 9223372036854775807 ELSE MAX(0, res_down) + excluded.res_down END,
				updated_at = excluded.updated_at`,
			memberID, cycleKey, agg.stdUp, agg.stdDown, agg.resUp, agg.resDown, nowMs,
		); err != nil {
			return nil, 0, err
		}

		stdDelta := satAddInt64(agg.stdUp, agg.stdDown)
		resDelta := satAddInt64(agg.resUp, agg.resDown)
		if _, err := tx.Exec(
			`INSERT INTO member_traffic_daily (member_id, day_key, std_bytes, res_bytes)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(member_id, day_key) DO UPDATE SET
				std_bytes = CASE WHEN MAX(0, std_bytes) > 9223372036854775807 - excluded.std_bytes THEN 9223372036854775807 ELSE MAX(0, std_bytes) + excluded.std_bytes END,
				res_bytes = CASE WHEN MAX(0, res_bytes) > 9223372036854775807 - excluded.res_bytes THEN 9223372036854775807 ELSE MAX(0, res_bytes) + excluded.res_bytes END`,
			memberID, dayKey, stdDelta, resDelta,
		); err != nil {
			return nil, 0, err
		}

		added := satAddInt64(stdDelta, resDelta)
		totalAdded = satAddInt64(totalAdded, added)

		if cycleKey == curCycleKey {
			effBytes := QuotaGBToBytes(ResolveEffectiveQuotaGB(agg.ref.quotaGb, defaultQuotaGB))
			if effBytes > 0 && prevUsed < effBytes && satAddInt64(prevUsed, added) >= effBytes {
				newlyExceeded = append(newlyExceeded, memberID)
			}
		}
	}

	// Keep dedup table bounded (24 hours is far beyond any agent retry window).
	_, _ = tx.Exec(`DELETE FROM member_traffic_batches WHERE created_at < ?`, nowMs-24*3600*1000)

	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	tx = nil
	return newlyExceeded, totalAdded, nil
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// UsageSyncThrottler prevents high-frequency per-user traffic ticks from exhausting
// Cloudflare Free KV's 1,000 writes/day budget while keeping Subscription-Userinfo reasonably fresh.
type UsageSyncThrottler struct {
	mu                sync.Mutex
	lastSyncAt        time.Time
	lastSyncedCycle   string
	lastSyncedUsed    map[string]int64
	pendingExceededAt time.Time
	minDeltaBytes     int64
	minInterval       time.Duration
}

func NewUsageSyncThrottler() *UsageSyncThrottler {
	return &UsageSyncThrottler{
		lastSyncedUsed: make(map[string]int64),
		minDeltaBytes:  workerUsageSyncMinDeltaBytes,
		minInterval:    workerUsageSyncMinInterval,
	}
}

func (u *UsageSyncThrottler) RecordSynced(cycleKey string, usedByMember map[string]int64, now time.Time) {
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.lastSyncAt = now
	u.lastSyncedCycle = cycleKey
	if !u.pendingExceededAt.IsZero() && !u.pendingExceededAt.After(now) {
		u.pendingExceededAt = time.Time{}
	}
	u.lastSyncedUsed = make(map[string]int64, len(usedByMember))
	for k, v := range usedByMember {
		u.lastSyncedUsed[k] = v
	}
}

// HasPendingExceeded reports whether a deferred newly-exceeded event is now eligible to sync
// after its 1-minute cooldown (used by the background sync loop even if traffic stops).
func (u *UsageSyncThrottler) HasPendingExceeded(now time.Time) bool {
	if u == nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return !u.pendingExceededAt.IsZero() && (u.lastSyncAt.IsZero() || now.Sub(u.lastSyncAt) >= time.Minute)
}

// ReadyForCheck performs a lightweight in-memory pre-check before hitting SQLite LoadCycleTrafficMap.
// If newlyExceeded fires inside the 1-minute cooldown, it retains pendingExceededAt so the edge
// crossing is never lost and will sync once the cooldown elapses.
func (u *UsageSyncThrottler) ReadyForCheck(cycleKey string, newlyExceeded bool, now time.Time) bool {
	if u == nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()

	if newlyExceeded {
		if u.pendingExceededAt.IsZero() || now.After(u.pendingExceededAt) {
			u.pendingExceededAt = now
		}
	}
	if u.lastSyncedCycle != "" && u.lastSyncedCycle != cycleKey {
		return true
	}
	if !u.pendingExceededAt.IsZero() && (u.lastSyncAt.IsZero() || now.Sub(u.lastSyncAt) >= time.Minute) {
		return true
	}
	if !u.lastSyncAt.IsZero() && now.Sub(u.lastSyncAt) < u.minInterval {
		return false
	}
	return true
}

// ShouldSync decides whether a traffic increment warrants a background Worker KV sync.
// If it returns true, it optimistically advances lastSyncAt to avoid concurrent stampedes.
func (u *UsageSyncThrottler) ShouldSync(cycleKey string, trafficMap map[string]memberTrafficRaw, newlyExceeded bool, now time.Time) bool {
	if u == nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()

	if newlyExceeded {
		if u.pendingExceededAt.IsZero() || now.After(u.pendingExceededAt) {
			u.pendingExceededAt = now
		}
	}
	if u.lastSyncedCycle != "" && u.lastSyncedCycle != cycleKey {
		u.lastSyncAt = now
		u.pendingExceededAt = time.Time{}
		return true
	}
	if !u.pendingExceededAt.IsZero() && (u.lastSyncAt.IsZero() || now.Sub(u.lastSyncAt) >= time.Minute) {
		u.lastSyncAt = now
		u.pendingExceededAt = time.Time{}
		return true
	}
	if !u.lastSyncAt.IsZero() && now.Sub(u.lastSyncAt) < u.minInterval {
		return false
	}
	for memberID, raw := range trafficMap {
		if raw.Unlimited {
			continue
		}
		cur := raw.TotalBytes()
		prev := u.lastSyncedUsed[memberID]
		diff := cur - prev
		if diff < 0 {
			diff = -diff
		}
		if diff >= u.minDeltaBytes {
			u.lastSyncAt = now
			return true
		}
	}
	return false
}
