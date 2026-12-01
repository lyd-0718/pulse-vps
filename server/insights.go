package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"time"
)

// Insights: three things derived from data the server already sees.
//   - availability: per-day uptime of every host and every external site, with the incidents behind it
//   - traffic forecast: where a host's quota is heading before the cycle resets
//   - certificates: when the TLS certificate of each external site expires
//
// Days are calendar days in UTC+8, the same convention the traffic cycle uses.

const (
	cstOffsetMs          = 8 * 3600_000
	dayMs                = 24 * 3600_000
	availabilityKeepDays = 120
	nodeSampleSecs       = 10
)

var insightStatements = []string{
	`CREATE TABLE IF NOT EXISTS availability_daily (
		kind TEXT NOT NULL,
		ref_id TEXT NOT NULL,
		day TEXT NOT NULL,
		up_secs INTEGER NOT NULL DEFAULT 0,
		down_secs INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (kind, ref_id, day)
	)`,
	`CREATE TABLE IF NOT EXISTS availability_incidents (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		kind TEXT NOT NULL,
		ref_id TEXT NOT NULL,
		start_ts INTEGER NOT NULL,
		end_ts INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX IF NOT EXISTS idx_incidents_ref ON availability_incidents(kind, ref_id, start_ts)`,
	`CREATE TABLE IF NOT EXISTS traffic_daily (
		node_id TEXT NOT NULL,
		day TEXT NOT NULL,
		rx_bytes INTEGER NOT NULL DEFAULT 0,
		tx_bytes INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (node_id, day)
	)`,
}

var insightColumns = []string{
	"ALTER TABLE probe_targets ADD COLUMN cert_not_after INTEGER DEFAULT 0",
	"ALTER TABLE probe_targets ADD COLUMN cert_issuer TEXT DEFAULT ''",
	"ALTER TABLE probe_targets ADD COLUMN cert_checked_at INTEGER DEFAULT 0",
	"ALTER TABLE probe_targets ADD COLUMN cert_error TEXT DEFAULT ''",
}

func (s *Store) migrateInsights() error {
	for _, stmt := range insightStatements {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate insights failed: %w", err)
		}
	}
	for _, q := range insightColumns {
		_, _ = s.db.Exec(q) // "duplicate column" on every start after the first
	}
	if s.GetSetting("availability_backfill") != "1" {
		if err := s.backfillAvailability(); err != nil {
			return fmt.Errorf("availability backfill failed: %w", err)
		}
		if _, err := s.db.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('availability_backfill', '1')"); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------- calendar

func dayKeyCST(ms int64) string {
	return time.UnixMilli(ms + cstOffsetMs).UTC().Format("2006-01-02")
}

// dayStartCST returns the instant (ms) at which the CST calendar day containing ms begins.
func dayStartCST(ms int64) int64 {
	shifted := ms + cstOffsetMs
	return shifted - shifted%dayMs - cstOffsetMs
}

// computeCycleBounds returns the start and end (ms) of the traffic cycle containing nowMs.
// A reset day past the end of a short month falls on that month's last day, as in computeCycleKey.
func computeCycleBounds(nowMs int64, resetDay int) (int64, int64) {
	if resetDay < 1 {
		resetDay = 1
	} else if resetDay > 31 {
		resetDay = 31
	}
	t := time.UnixMilli(nowMs + cstOffsetMs).UTC()
	resetIn := func(year int, month time.Month) time.Time {
		day := resetDay
		if dim := daysInMonthUTC(year, month); day > dim {
			day = dim
		}
		return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	}
	start := resetIn(t.Year(), t.Month())
	if t.Before(start) {
		prev := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
		start = resetIn(prev.Year(), prev.Month())
	}
	next := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
	end := resetIn(next.Year(), next.Month())
	return start.UnixMilli() - cstOffsetMs, end.UnixMilli() - cstOffsetMs
}

// ---------------------------------------------------------------- availability: recording

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func addAvailability(db execer, kind, ref, day string, upSecs, downSecs int64) error {
	if upSecs == 0 && downSecs == 0 {
		return nil
	}
	_, err := db.Exec(
		`INSERT INTO availability_daily (kind, ref_id, day, up_secs, down_secs) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(kind, ref_id, day) DO UPDATE SET
			up_secs = MAX(0, up_secs + excluded.up_secs),
			down_secs = MAX(0, down_secs + excluded.down_secs)`,
		kind, ref, day, upSecs, downSecs,
	)
	return err
}

func (s *Store) openIncidentID(kind, ref string) int64 {
	var id int64
	_ = s.db.QueryRow(
		"SELECT id FROM availability_incidents WHERE kind = ? AND ref_id = ? AND end_ts = 0 ORDER BY id DESC LIMIT 1",
		kind, ref,
	).Scan(&id)
	return id
}

// fleetSilenceMs is how long every healthy host must have been silent, all at the same moment, for
// the silence to be put down to this server's own network rather than to the hosts.
const fleetSilenceMs = 20_000

// SampleNodeAvailability is called every nodeSampleSecs. A host counts as down once it has been
// silent for longer than the online window; the incident is dated from its last report, and the
// seconds that were provisionally counted as up while it was already silent are moved to down.
//
// Two kinds of silence are not the hosts' fault and are left unrecorded ("no data"):
//   - this server not running: nothing is sampled at all;
//   - this server cut off from the network: every healthy host goes quiet at the same moment.
//     Hosts in different data centres do not fail in the same second, so when two or more healthy
//     hosts are all silent together nothing is booked, and silence is measured from the end of
//     that stretch so the last host to reconnect is not handed an outage it did not have.
func (s *Store) SampleNodeAvailability(now int64) error {
	rows, err := s.db.Query("SELECT id, last_seen_at FROM nodes WHERE last_seen_at > 0")
	if err != nil {
		return err
	}
	type seen struct {
		id   string
		last int64
		open int64
	}
	var nodes []seen
	for rows.Next() {
		var n seen
		if err := rows.Scan(&n.id, &n.last); err == nil {
			nodes = append(nodes, n)
		}
	}
	rows.Close()

	healthy, healthySilent := 0, 0
	for i := range nodes {
		nodes[i].open = s.openIncidentID("node", nodes[i].id)
		if nodes[i].open == 0 {
			healthy++
			if now-nodes[i].last > fleetSilenceMs {
				healthySilent++
			}
		}
	}
	if healthy >= 2 && healthySilent == healthy {
		s.fleetSilentAt = now
		return nil
	}

	day := dayKeyCST(now)
	for _, n := range nodes {
		online := now-n.last <= onlineWindowMs
		switch {
		case online && n.open != 0:
			_, _ = s.db.Exec("UPDATE availability_incidents SET end_ts = ? WHERE id = ?", now, n.open)
			_ = addAvailability(s.db, "node", n.id, day, nodeSampleSecs, 0)
		case online:
			_ = addAvailability(s.db, "node", n.id, day, nodeSampleSecs, 0)
		case n.open != 0:
			_ = addAvailability(s.db, "node", n.id, day, 0, nodeSampleSecs)
		default:
			since, provisionalUp := n.last, true
			if s.fleetSilentAt > since {
				// It was last heard before a fleet-wide silence: only what follows that counts.
				since, provisionalUp = s.fleetSilentAt, false
			}
			silent := (now - since) / 1000
			if silent*1000 <= onlineWindowMs {
				continue
			}
			if silent > 3600 {
				// Already long gone when first looked at: do not claim an outage nobody observed.
				since, silent, provisionalUp = now-nodeSampleSecs*1000, nodeSampleSecs, false
			}
			_, _ = s.db.Exec("INSERT INTO availability_incidents (kind, ref_id, start_ts) VALUES ('node', ?, ?)", n.id, since)
			var moveFromUp int64
			if provisionalUp {
				moveFromUp = silent - nodeSampleSecs
			}
			_ = addAvailability(s.db, "node", n.id, day, -moveFromUp, silent)
		}
	}
	return nil
}

// RecordSiteSample books one external probe result. The sample stands for the time since the
// previous probe of the same target, so manual "probe now" runs do not inflate the totals.
func (s *Store) RecordSiteSample(targetID string, ts int64, ok bool) {
	var prev int64
	_ = s.db.QueryRow("SELECT COALESCE(MAX(ts), 0) FROM edge_probe_history WHERE target_id = ? AND ts < ?", targetID, ts).Scan(&prev)
	secs := int64(120)
	if prev > 0 {
		secs = (ts - prev) / 1000
		if secs < 1 {
			secs = 1
		} else if secs > 300 {
			secs = 300
		}
	}
	day := dayKeyCST(ts)
	open := s.openIncidentID("site", targetID)
	if ok {
		_ = addAvailability(s.db, "site", targetID, day, secs, 0)
		if open != 0 {
			_, _ = s.db.Exec("UPDATE availability_incidents SET end_ts = ? WHERE id = ?", ts, open)
		}
		return
	}
	_ = addAvailability(s.db, "site", targetID, day, 0, secs)
	if open == 0 {
		_, _ = s.db.Exec("INSERT INTO availability_incidents (kind, ref_id, start_ts) VALUES ('site', ?, ?)", targetID, ts)
	}
}

// ---------------------------------------------------------------- availability: backfill

type span struct{ start, end int64 }

// splitByDay hands out the seconds of [start, end) to the CST days they fall on.
func splitByDay(start, end int64, add func(day string, secs int64)) {
	for start < end {
		next := dayStartCST(start) + dayMs
		if next > end {
			next = end
		}
		if secs := (next - start) / 1000; secs > 0 {
			add(dayKeyCST(start), secs)
		}
		start = next
	}
}

type backfillResult struct {
	up        map[string]int64 // key: ref|day
	down      map[string]int64
	incidents map[string][]span // key: ref
}

// intersectSpans returns the parts covered by both (sorted, disjoint) lists.
func intersectSpans(a, b []span) []span {
	var out []span
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		lo, hi := a[i].start, a[i].end
		if b[j].start > lo {
			lo = b[j].start
		}
		if b[j].end < hi {
			hi = b[j].end
		}
		if hi > lo {
			out = append(out, span{lo, hi})
		}
		if a[i].end < b[j].end {
			i++
		} else {
			j++
		}
	}
	return out
}

// deriveNodeAvailability reconstructs uptime from the once-a-minute history rows. A host missing
// rows while another host kept reporting was down. Silence shared by every host that existed at
// the time is this server's own downtime or network (or, in this project's history, the cut-over
// from the previous control plane) and is excluded rather than blamed on the hosts.
// Resolution is one minute, so outages shorter than that can be missed.
func deriveNodeAvailability(samples map[string][]int64) backfillResult {
	res := backfillResult{up: map[string]int64{}, down: map[string]int64{}, incidents: map[string][]span{}}
	silences := map[string][]span{}
	firstSeen := map[string]int64{}
	for ref, ts := range samples {
		sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
		if len(ts) > 0 {
			firstSeen[ref] = ts[0]
		}
		for i := 1; i < len(ts); i++ {
			if ts[i]-ts[i-1] > 110_000 {
				silences[ref] = append(silences[ref], span{ts[i-1], ts[i]})
			}
		}
	}
	for ref, ts := range samples {
		for _, t := range ts {
			res.up[ref+"|"+dayKeyCST(t)] += historyIntervalMs / 1000
		}
		for _, gap := range silences[ref] {
			// The part of this gap during which every other host that already existed was silent too
			shared := []span{gap}
			others := 0
			for other, first := range firstSeen {
				if other == ref || first >= gap.start {
					continue
				}
				others++
				shared = intersectSpans(shared, silences[other])
			}
			var sharedMs int64
			if others > 0 {
				for _, sp := range shared {
					sharedMs += sp.end - sp.start
				}
			}
			// One interval of the gap is the normal spacing between rows; the rest is silence.
			silentMs := (gap.end - gap.start) - historyIntervalMs - sharedMs
			if silentMs < 45_000 {
				continue
			}
			start := gap.end - silentMs
			res.incidents[ref] = append(res.incidents[ref], span{start, gap.end})
			splitByDay(start, gap.end, func(day string, secs int64) { res.down[ref+"|"+day] += secs })
		}
	}
	return res
}

func (s *Store) backfillAvailability() error {
	samples := map[string][]int64{}
	// History rows of hosts that were deleted since are ignored: they must not vouch for the server
	// having been reachable, and nothing would display them.
	rows, err := s.db.Query("SELECT node_id, ts FROM metrics_history WHERE node_id IN (SELECT id FROM nodes) ORDER BY ts ASC")
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		var ts int64
		if err := rows.Scan(&id, &ts); err == nil {
			samples[id] = append(samples[id], ts)
		}
	}
	rows.Close()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	derived := deriveNodeAvailability(samples)
	write := func(kind string, totals map[string]int64, isDown bool) error {
		for key, secs := range totals {
			var ref, day string
			for i := len(key) - 1; i >= 0; i-- {
				if key[i] == '|' {
					ref, day = key[:i], key[i+1:]
					break
				}
			}
			up, down := secs, int64(0)
			if isDown {
				up, down = 0, secs
			}
			if err := addAvailability(tx, kind, ref, day, up, down); err != nil {
				return err
			}
		}
		return nil
	}
	if err := write("node", derived.up, false); err != nil {
		return err
	}
	if err := write("node", derived.down, true); err != nil {
		return err
	}
	for ref, list := range derived.incidents {
		for _, sp := range list {
			if _, err := tx.Exec("INSERT INTO availability_incidents (kind, ref_id, start_ts, end_ts) VALUES ('node', ?, ?, ?)", ref, sp.start, sp.end); err != nil {
				return err
			}
		}
	}

	// External sites: every stored probe stands for one two-minute interval.
	siteUp, siteDown := map[string]int64{}, map[string]int64{}
	failingSince := map[string]int64{}
	probes, err := tx.Query("SELECT target_id, ts, ok FROM edge_probe_history ORDER BY ts ASC")
	if err != nil {
		return err
	}
	type closed struct {
		ref string
		sp  span
	}
	var siteIncidents []closed
	for probes.Next() {
		var id string
		var ts int64
		var ok int
		if err := probes.Scan(&id, &ts, &ok); err != nil {
			continue
		}
		key := id + "|" + dayKeyCST(ts)
		if ok == 1 {
			siteUp[key] += 120
			if since, failing := failingSince[id]; failing {
				siteIncidents = append(siteIncidents, closed{id, span{since, ts}})
				delete(failingSince, id)
			}
		} else {
			siteDown[key] += 120
			if _, failing := failingSince[id]; !failing {
				failingSince[id] = ts
			}
		}
	}
	probes.Close()
	if err := write("site", siteUp, false); err != nil {
		return err
	}
	if err := write("site", siteDown, true); err != nil {
		return err
	}
	for _, c := range siteIncidents {
		if _, err := tx.Exec("INSERT INTO availability_incidents (kind, ref_id, start_ts, end_ts) VALUES ('site', ?, ?, ?)", c.ref, c.sp.start, c.sp.end); err != nil {
			return err
		}
	}
	for ref, since := range failingSince {
		if _, err := tx.Exec("INSERT INTO availability_incidents (kind, ref_id, start_ts) VALUES ('site', ?, ?)", ref, since); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---------------------------------------------------------------- availability: reading

type AvailabilityDay struct {
	Up   int64 `json:"u"`
	Down int64 `json:"d"`
}

type AvailabilityIncident struct {
	Start int64 `json:"s"`
	End   int64 `json:"e"` // 0 while still ongoing
}

type AvailabilitySeries struct {
	Kind      string                 `json:"kind"` // node | site
	ID        string                 `json:"id"`
	Days      []*AvailabilityDay     `json:"days"` // aligned with AvailabilityResponse.Days; nil = no data
	Incidents []AvailabilityIncident `json:"incidents"`
}

type AvailabilityResponse struct {
	Days       []string             `json:"days"` // oldest first, CST calendar days
	Series     []AvailabilitySeries `json:"series"`
	ServerTime int64                `json:"serverTime"`
}

func (s *Store) GetAvailability(days int) (AvailabilityResponse, error) {
	if days < 1 {
		days = 90
	} else if days > availabilityKeepDays {
		days = availabilityKeepDays
	}
	now := time.Now().UnixMilli()
	today := dayStartCST(now)
	resp := AvailabilityResponse{ServerTime: now, Days: make([]string, days), Series: []AvailabilitySeries{}}
	index := map[string]int{}
	for i := 0; i < days; i++ {
		key := dayKeyCST(today - int64(days-1-i)*dayMs)
		resp.Days[i] = key
		index[key] = i
	}
	cutoff := today - int64(days-1)*dayMs

	type ref struct{ kind, id string }
	var refs []ref
	nodes, err := s.db.Query("SELECT id FROM nodes ORDER BY sort_order ASC, created_at ASC")
	if err != nil {
		return resp, err
	}
	for nodes.Next() {
		var id string
		if nodes.Scan(&id) == nil {
			refs = append(refs, ref{"node", id})
		}
	}
	nodes.Close()
	sites, err := s.db.Query("SELECT id FROM probe_targets WHERE type = 'http_edge' ORDER BY created_at ASC")
	if err != nil {
		return resp, err
	}
	for sites.Next() {
		var id string
		if sites.Scan(&id) == nil {
			refs = append(refs, ref{"site", id})
		}
	}
	sites.Close()

	pos := map[string]int{}
	for i, r := range refs {
		pos[r.kind+"|"+r.id] = i
		resp.Series = append(resp.Series, AvailabilitySeries{
			Kind: r.kind, ID: r.id,
			Days:      make([]*AvailabilityDay, days),
			Incidents: []AvailabilityIncident{},
		})
	}

	daily, err := s.db.Query("SELECT kind, ref_id, day, up_secs, down_secs FROM availability_daily WHERE day >= ?", resp.Days[0])
	if err != nil {
		return resp, err
	}
	for daily.Next() {
		var kind, id, day string
		var up, down int64
		if daily.Scan(&kind, &id, &day, &up, &down) != nil {
			continue
		}
		si, okSeries := pos[kind+"|"+id]
		di, okDay := index[day]
		if okSeries && okDay && up+down > 0 {
			resp.Series[si].Days[di] = &AvailabilityDay{Up: up, Down: down}
		}
	}
	daily.Close()

	incidents, err := s.db.Query(
		"SELECT kind, ref_id, start_ts, end_ts FROM availability_incidents WHERE end_ts = 0 OR end_ts >= ? ORDER BY start_ts ASC",
		cutoff,
	)
	if err != nil {
		return resp, err
	}
	for incidents.Next() {
		var kind, id string
		var start, end int64
		if incidents.Scan(&kind, &id, &start, &end) != nil {
			continue
		}
		if si, ok := pos[kind+"|"+id]; ok {
			resp.Series[si].Incidents = append(resp.Series[si].Incidents, AvailabilityIncident{Start: start, End: end})
		}
	}
	incidents.Close()
	return resp, nil
}

func (s *Store) pruneInsights(now int64) {
	cutoffDay := dayKeyCST(now - availabilityKeepDays*dayMs)
	_, _ = s.db.Exec("DELETE FROM availability_daily WHERE day < ?", cutoffDay)
	_, _ = s.db.Exec("DELETE FROM traffic_daily WHERE day < ?", cutoffDay)
	_, _ = s.db.Exec("DELETE FROM availability_incidents WHERE end_ts > 0 AND end_ts < ?", now-availabilityKeepDays*dayMs)
	// Rows of hosts and sites that have since been deleted
	_, _ = s.db.Exec("DELETE FROM availability_daily WHERE kind = 'node' AND ref_id NOT IN (SELECT id FROM nodes)")
	_, _ = s.db.Exec("DELETE FROM availability_daily WHERE kind = 'site' AND ref_id NOT IN (SELECT id FROM probe_targets)")
	_, _ = s.db.Exec("DELETE FROM availability_incidents WHERE kind = 'node' AND ref_id NOT IN (SELECT id FROM nodes)")
	_, _ = s.db.Exec("DELETE FROM availability_incidents WHERE kind = 'site' AND ref_id NOT IN (SELECT id FROM probe_targets)")
	_, _ = s.db.Exec("DELETE FROM traffic_daily WHERE node_id NOT IN (SELECT id FROM nodes)")
}

// ---------------------------------------------------------------- traffic forecast

type TrafficForecast struct {
	DailyBytes     int64  `json:"dailyBytes"`          // estimated usage per day, by the host's counting mode
	Basis          string `json:"basis"`               // recent (last full days) | cycle (average since reset)
	BasisDays      int    `json:"basisDays"`           // how many days the estimate rests on
	ProjectedBytes int64  `json:"projectedBytes"`      // expected usage when the cycle ends
	ExhaustAt      int64  `json:"exhaustAt,omitempty"` // when the quota runs out, if before the cycle ends
	CycleStart     int64  `json:"cycleStart"`
	CycleEnd       int64  `json:"cycleEnd"`
}

type recentUsage struct {
	dailyBytes int64
	days       int
	computedAt int64
}

var (
	recentUsageMu    sync.Mutex
	recentUsageCache = map[string]recentUsage{}
)

func InvalidateForecastCache(nodeID string) {
	prefix := nodeID + "|"
	recentUsageMu.Lock()
	for k := range recentUsageCache {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(recentUsageCache, k)
		}
	}
	recentUsageMu.Unlock()
}

// recentDailyUsage averages the last full days (up to 7) of counted traffic. It is cached for ten
// minutes because the bootstrap payload that carries the forecast is rebuilt about once a second.
func (s *Store) recentDailyUsage(nodeID, mode string, now int64) (int64, int) {
	key := nodeID + "|" + mode
	recentUsageMu.Lock()
	cached, ok := recentUsageCache[key]
	recentUsageMu.Unlock()
	if ok && now-cached.computedAt < 600_000 {
		return cached.dailyBytes, cached.days
	}
	today := dayKeyCST(now)
	rows, err := s.db.Query(
		"SELECT rx_bytes, tx_bytes FROM traffic_daily WHERE node_id = ? AND day < ? AND day >= ? ORDER BY day DESC LIMIT 7",
		nodeID, today, dayKeyCST(now-8*dayMs),
	)
	var total int64
	days := 0
	if err == nil {
		for rows.Next() {
			var rx, tx int64
			if rows.Scan(&rx, &tx) == nil {
				total += computeTrafficUsed(rx, tx, mode)
				days++
			}
		}
		rows.Close()
	}
	out := recentUsage{computedAt: now, days: days}
	if days > 0 {
		out.dailyBytes = total / int64(days)
	}
	recentUsageMu.Lock()
	recentUsageCache[key] = out
	recentUsageMu.Unlock()
	return out.dailyBytes, out.days
}

// forecastTraffic projects usage to the end of the cycle. With three or more full days on record it
// uses their average (it follows a change in behaviour within days); before that it falls back to
// the average since the cycle began, and it gives no forecast in the first half day of a cycle.
func forecastTraffic(now, usedBytes, limitBytes int64, resetDay int, recentDaily int64, recentDays int) *TrafficForecast {
	start, end := computeCycleBounds(now, resetDay)
	elapsedDays := float64(now-start) / dayMs
	remainingDays := float64(end-now) / dayMs
	if remainingDays < 0 {
		remainingDays = 0
	}
	f := &TrafficForecast{CycleStart: start, CycleEnd: end}
	var perDay float64
	switch {
	case recentDays >= 3:
		perDay, f.Basis, f.BasisDays = float64(recentDaily), "recent", recentDays
	case elapsedDays >= 0.5:
		perDay, f.Basis = float64(usedBytes)/elapsedDays, "cycle"
		f.BasisDays = int(elapsedDays + 0.5)
		if f.BasisDays < 1 {
			f.BasisDays = 1
		}
	default:
		return nil
	}
	f.DailyBytes = int64(perDay)
	f.ProjectedBytes = usedBytes + int64(perDay*remainingDays)
	if limitBytes > 0 {
		switch {
		case usedBytes >= limitBytes:
			f.ExhaustAt = now
		case perDay > 0:
			at := now + int64(float64(limitBytes-usedBytes)/perDay*dayMs)
			if at < end {
				f.ExhaustAt = at
			}
		}
	}
	return f
}

func (s *Store) attachForecast(dto *NodeDto, now int64) {
	if dto.LastSeenAt == 0 {
		return
	}
	base := int64(normalizeUnitBase(dto.TrafficUnitBase, 1024))
	limit := int64(dto.TrafficLimitGb * float64(base*base*base))
	daily, days := s.recentDailyUsage(dto.ID, dto.TrafficMode, now)
	dto.TrafficForecast = forecastTraffic(now, dto.TrafficUsedByte, limit, dto.TrafficResetDay, daily, days)
}

// ---------------------------------------------------------------- certificates

type certInfo struct {
	notAfter int64
	issuer   string
	problem  string // non-empty when the certificate itself is why the request failed
}

func describeIssuer(c *x509.Certificate) string {
	if len(c.Issuer.Organization) > 0 {
		return c.Issuer.Organization[0]
	}
	return c.Issuer.CommonName
}

// certProblem names the certificate fault behind a failed request, or "" if the failure is not
// about the certificate.
func certProblem(err error) string {
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) {
		if invalid.Reason == x509.Expired {
			return "证书已过期"
		}
		return "证书无效"
	}
	var host x509.HostnameError
	if errors.As(err, &host) {
		return "证书域名不匹配"
	}
	var authority x509.UnknownAuthorityError
	if errors.As(err, &authority) {
		return "证书不受信任"
	}
	return ""
}

// fetchLeafCertificate reads the certificate a host presents without trusting it. It is only used
// to learn the expiry date of a certificate that the normal, verified request already rejected.
func fetchLeafCertificate(ctx context.Context, rawURL string) *x509.Certificate {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return nil
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 6 * time.Second},
		Config:    &tls.Config{ServerName: u.Hostname(), InsecureSkipVerify: true}, // inspection only, nothing is sent
	}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return nil
	}
	defer conn.Close()
	tlsConn, ok := conn.(*tls.Conn)
	if !ok {
		return nil
	}
	if certs := tlsConn.ConnectionState().PeerCertificates; len(certs) > 0 {
		return certs[0]
	}
	return nil
}

// newProbeClient returns an HTTP client for one probe, plus a getter for the certificate presented
// by the first host it connected to (the probed URL itself, not wherever it redirects).
func newProbeClient() (*http.Client, func() *x509.Certificate, func()) {
	var mu sync.Mutex
	var first *x509.Certificate
	transport := &http.Transport{
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   6 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		TLSClientConfig: &tls.Config{
			VerifyConnection: func(cs tls.ConnectionState) error {
				mu.Lock()
				if first == nil && len(cs.PeerCertificates) > 0 {
					first = cs.PeerCertificates[0]
				}
				mu.Unlock()
				return nil
			},
		},
	}
	client := &http.Client{Timeout: 8 * time.Second, Transport: transport}
	leaf := func() *x509.Certificate {
		mu.Lock()
		defer mu.Unlock()
		return first
	}
	return client, leaf, transport.CloseIdleConnections
}

func (s *Store) saveCertificate(targetID string, now int64, info certInfo) {
	if info.notAfter == 0 && info.problem == "" {
		return
	}
	if info.notAfter == 0 {
		// The request failed on the certificate but it could not be read: keep the last known date.
		_, _ = s.db.Exec("UPDATE probe_targets SET cert_checked_at = ?, cert_error = ? WHERE id = ?", now, info.problem, targetID)
		return
	}
	_, _ = s.db.Exec(
		"UPDATE probe_targets SET cert_not_after = ?, cert_issuer = ?, cert_checked_at = ?, cert_error = ? WHERE id = ?",
		info.notAfter, info.issuer, now, info.problem, targetID,
	)
}
