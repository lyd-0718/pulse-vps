package main

import (
	"path/filepath"
	"testing"
	"time"
)

func cst(t *testing.T, value string) int64 {
	t.Helper()
	loc := time.FixedZone("CST", 8*3600)
	parsed, err := time.ParseInLocation("2006-01-02 15:04:05", value, loc)
	if err != nil {
		t.Fatalf("bad time %q: %v", value, err)
	}
	return parsed.UnixMilli()
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestComputeCycleBounds(t *testing.T) {
	cases := []struct {
		name       string
		now        string
		resetDay   int
		start, end string
	}{
		{"after reset day", "2026-11-30 12:00:00", 24, "2026-11-24 00:00:00", "2026-12-24 00:00:00"},
		{"before reset day", "2026-11-10 08:00:00", 24, "2026-10-24 00:00:00", "2026-11-24 00:00:00"},
		{"on reset day at midnight", "2026-11-24 00:00:00", 24, "2026-11-24 00:00:00", "2026-12-24 00:00:00"},
		{"reset day past month end", "2027-02-28 09:00:00", 31, "2027-02-28 00:00:00", "2027-03-31 00:00:00"},
		{"year boundary", "2027-01-03 09:00:00", 5, "2026-12-05 00:00:00", "2027-01-05 00:00:00"},
	}
	for _, c := range cases {
		start, end := computeCycleBounds(cst(t, c.now), c.resetDay)
		if start != cst(t, c.start) || end != cst(t, c.end) {
			t.Errorf("%s: got %s .. %s", c.name,
				time.UnixMilli(start).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04"),
				time.UnixMilli(end).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04"))
		}
	}
}

func TestCycleBoundsAgreeWithCycleKey(t *testing.T) {
	// The forecast and the usage counter must agree on which cycle an instant belongs to.
	for _, resetDay := range []int{1, 15, 24, 31} {
		for day := 0; day < 400; day++ {
			now := cst(t, "2026-01-01 03:30:00") + int64(day)*dayMs
			start, end := computeCycleBounds(now, resetDay)
			if now < start || now >= end {
				t.Fatalf("resetDay %d day %d: now outside its own cycle", resetDay, day)
			}
			if computeCycleKey(start, resetDay) != computeCycleKey(now, resetDay) {
				t.Fatalf("resetDay %d day %d: cycle start has a different key", resetDay, day)
			}
			if computeCycleKey(end, resetDay) == computeCycleKey(now, resetDay) {
				t.Fatalf("resetDay %d day %d: cycle end still has the same key", resetDay, day)
			}
		}
	}
}

func TestForecastTraffic(t *testing.T) {
	const gb = int64(1 << 30)
	now := cst(t, "2026-11-30 00:00:00") // 6 days into a cycle that resets on the 24th, 24 days left

	// Too early in the cycle and no daily history yet: no forecast.
	if f := forecastTraffic(cst(t, "2026-11-24 06:00:00"), gb, 100*gb, 24, 0, 0); f != nil {
		t.Fatalf("expected no forecast in the first hours of a cycle, got %+v", f)
	}

	// Cycle average: 60 GB in 6 days = 10 GB/day, 24 days left -> 300 GB, never reaching 1000 GB.
	f := forecastTraffic(now, 60*gb, 1000*gb, 24, 0, 0)
	if f == nil || f.Basis != "cycle" || f.DailyBytes != 10*gb || f.ProjectedBytes != 300*gb || f.ExhaustAt != 0 {
		t.Fatalf("cycle forecast wrong: %+v", f)
	}

	// Recent days win once there are three of them: 20 GB/day -> 60 + 480 = 540 GB.
	f = forecastTraffic(now, 60*gb, 1000*gb, 24, 20*gb, 5)
	if f == nil || f.Basis != "recent" || f.BasisDays != 5 || f.ProjectedBytes != 540*gb {
		t.Fatalf("recent forecast wrong: %+v", f)
	}

	// Quota of 200 GB at 20 GB/day with 60 used: 7 more days, well before the reset.
	f = forecastTraffic(now, 60*gb, 200*gb, 24, 20*gb, 5)
	if f == nil || f.ExhaustAt != now+7*dayMs {
		t.Fatalf("exhaust date wrong: %+v", f)
	}

	// Already over quota.
	f = forecastTraffic(now, 250*gb, 200*gb, 24, 20*gb, 5)
	if f == nil || f.ExhaustAt != now {
		t.Fatalf("over-quota forecast wrong: %+v", f)
	}

	// No quota configured: a projection but never an exhaust date.
	f = forecastTraffic(now, 60*gb, 0, 24, 20*gb, 5)
	if f == nil || f.ExhaustAt != 0 || f.ProjectedBytes != 540*gb {
		t.Fatalf("unlimited forecast wrong: %+v", f)
	}
}

func TestDeriveNodeAvailability(t *testing.T) {
	base := cst(t, "2026-11-29 10:00:00")
	minute := int64(60_000)
	samples := map[string][]int64{}
	for i := int64(0); i < 60; i++ {
		// Both hosts go quiet for minutes 40..44: that is the server being down, not the hosts.
		if i >= 40 && i <= 44 {
			continue
		}
		samples["steady"] = append(samples["steady"], base+i*minute)
		// "flaky" additionally misses minutes 10..14 while "steady" keeps reporting.
		if i >= 10 && i <= 14 {
			continue
		}
		samples["flaky"] = append(samples["flaky"], base+i*minute)
	}
	got := deriveNodeAvailability(samples)

	if n := len(got.incidents["steady"]); n != 0 {
		t.Fatalf("steady host must have no incidents, got %d", n)
	}
	incidents := got.incidents["flaky"]
	if len(incidents) != 1 {
		t.Fatalf("flaky host should have exactly one incident, got %d", len(incidents))
	}
	// Rows at minute 9 and minute 15: six minutes apart, one of which is normal spacing.
	if secs := (incidents[0].end - incidents[0].start) / 1000; secs != 300 {
		t.Fatalf("incident should last 300s, got %d", secs)
	}
	day := dayKeyCST(base)
	if down := got.down["flaky|"+day]; down != 300 {
		t.Fatalf("flaky down seconds = %d, want 300", down)
	}
	if down := got.down["steady|"+day]; down != 0 {
		t.Fatalf("steady down seconds = %d, want 0", down)
	}
	if up := got.up["steady|"+day]; up != 55*60 {
		t.Fatalf("steady up seconds = %d, want %d", up, 55*60)
	}
}

func TestDeriveNodeAvailabilitySplitsAcrossMidnight(t *testing.T) {
	// "other" reports every minute; "host" is silent from 23:50 to 00:20.
	start := cst(t, "2026-11-28 23:00:00")
	samples := map[string][]int64{}
	for i := int64(0); i < 120; i++ {
		ts := start + i*60_000
		samples["other"] = append(samples["other"], ts)
		if i > 50 && i < 80 {
			continue
		}
		samples["host"] = append(samples["host"], ts)
	}
	got := deriveNodeAvailability(samples)
	first, second := got.down["host|2026-11-28"], got.down["host|2026-11-29"]
	if first <= 0 || second <= 0 {
		t.Fatalf("outage should be booked on both days, got %d and %d", first, second)
	}
	// Rows at 23:50 and 00:20: thirty minutes apart, one of which is normal spacing.
	if first+second != 29*60 {
		t.Fatalf("total down = %d, want %d", first+second, 29*60)
	}
}

func insertTestNode(t *testing.T, store *Store, id string, lastSeen int64) {
	t.Helper()
	if _, err := store.db.Exec(
		"INSERT INTO nodes (id, name, token_hash, last_seen_at, created_at) VALUES (?, ?, ?, ?, ?)",
		id, id, "hash-"+id, lastSeen, lastSeen,
	); err != nil {
		t.Fatalf("insert node: %v", err)
	}
}

func TestSampleNodeAvailability(t *testing.T) {
	store := newTestStore(t)
	t0 := cst(t, "2026-11-30 09:00:00")
	insertTestNode(t, store, "n1", t0)
	insertTestNode(t, store, "never-reported", 0)
	_, _ = store.db.Exec("UPDATE nodes SET last_seen_at = 0 WHERE id = 'never-reported'")

	tick := func(now int64, reporting bool) {
		if reporting {
			_, _ = store.db.Exec("UPDATE nodes SET last_seen_at = ? WHERE id = 'n1'", now)
		}
		if err := store.SampleNodeAvailability(now); err != nil {
			t.Fatalf("sample: %v", err)
		}
	}
	// One minute healthy, then two minutes silent, then healthy again.
	now := t0
	for i := 0; i < 6; i++ {
		now += nodeSampleSecs * 1000
		tick(now, true)
	}
	lastReport := now
	for i := 0; i < 12; i++ {
		now += nodeSampleSecs * 1000
		tick(now, false)
	}
	now += nodeSampleSecs * 1000
	tick(now, true)

	var up, down int64
	if err := store.db.QueryRow("SELECT up_secs, down_secs FROM availability_daily WHERE kind='node' AND ref_id='n1'").Scan(&up, &down); err != nil {
		t.Fatalf("read daily: %v", err)
	}
	// Silence is dated from the last report: 120s, not 120s minus the 45s it took to notice.
	if down != 120 {
		t.Fatalf("down seconds = %d, want 120", down)
	}
	if up != 70 {
		t.Fatalf("up seconds = %d, want 70", up)
	}
	var start, end int64
	if err := store.db.QueryRow("SELECT start_ts, end_ts FROM availability_incidents WHERE kind='node' AND ref_id='n1'").Scan(&start, &end); err != nil {
		t.Fatalf("read incident: %v", err)
	}
	if start != lastReport || end != now {
		t.Fatalf("incident %d..%d, want %d..%d", start, end, lastReport, now)
	}
	var rows int
	_ = store.db.QueryRow("SELECT COUNT(*) FROM availability_daily WHERE ref_id='never-reported'").Scan(&rows)
	if rows != 0 {
		t.Fatalf("a host that never reported must not be tracked")
	}
}

func TestRecordSiteSampleAndRead(t *testing.T) {
	store := newTestStore(t)
	now := time.Now().UnixMilli()
	if _, err := store.db.Exec(
		"INSERT INTO probe_targets (id, name, type, target, created_at) VALUES ('s1', 'site', 'http_edge', 'https://example.com', ?)", now,
	); err != nil {
		t.Fatalf("insert target: %v", err)
	}
	record := func(ts int64, ok bool) {
		store.RecordSiteSample("s1", ts, ok)
		okInt := 0
		if ok {
			okInt = 1
		}
		_, _ = store.db.Exec("INSERT INTO edge_probe_history (target_id, ts, ok) VALUES ('s1', ?, ?)", ts, okInt)
	}
	base := now - 10*60_000
	record(base, true)          // first sample: assumed 120s
	record(base+120_000, false) // 120s down, incident opens
	record(base+150_000, false) // manual re-probe 30s later: only 30s more
	record(base+270_000, true)  // recovered, incident closes

	resp, err := store.GetAvailability(7)
	if err != nil {
		t.Fatalf("get availability: %v", err)
	}
	if len(resp.Days) != 7 || len(resp.Series) != 1 {
		t.Fatalf("unexpected shape: %d days, %d series", len(resp.Days), len(resp.Series))
	}
	series := resp.Series[0]
	var up, down int64
	for _, d := range series.Days {
		if d != nil {
			up += d.Up
			down += d.Down
		}
	}
	if up != 240 || down != 150 {
		t.Fatalf("site totals up=%d down=%d, want 240 / 150", up, down)
	}
	if len(series.Incidents) != 1 || series.Incidents[0].Start != base+120_000 || series.Incidents[0].End != base+270_000 {
		t.Fatalf("site incident wrong: %+v", series.Incidents)
	}
}

func TestTrafficDailyFeedsForecast(t *testing.T) {
	store := newTestStore(t)
	now := time.Now().UnixMilli()
	insertTestNode(t, store, "n1", now)
	const gb = int64(1 << 30)
	for i := 1; i <= 4; i++ {
		_, _ = store.db.Exec("INSERT INTO traffic_daily (node_id, day, rx_bytes, tx_bytes) VALUES ('n1', ?, ?, ?)",
			dayKeyCST(now-int64(i)*dayMs), 3*gb, 1*gb)
	}
	// Today's partial day must not drag the average down.
	_, _ = store.db.Exec("INSERT INTO traffic_daily (node_id, day, rx_bytes, tx_bytes) VALUES ('n1', ?, 1, 1)", dayKeyCST(now))

	if daily, days := store.recentDailyUsage("n1", "both", now); days != 4 || daily != 4*gb {
		t.Fatalf("both: %d bytes over %d days", daily, days)
	}
	if daily, _ := store.recentDailyUsage("n1", "max", now); daily != 3*gb {
		t.Fatalf("max mode: %d", daily)
	}
	if daily, _ := store.recentDailyUsage("n1", "tx", now); daily != 1*gb {
		t.Fatalf("tx mode: %d", daily)
	}
}

func TestBackfillFromStoredHistory(t *testing.T) {
	store := newTestStore(t)
	base := cst(t, "2026-11-29 10:00:00")
	insertTestNode(t, store, "a", base)
	insertTestNode(t, store, "b", base)
	// A host deleted since: its rows must neither be backfilled nor hide b's outage.
	for i := int64(0); i < 30; i++ {
		_, _ = store.db.Exec("INSERT INTO metrics_history (node_id, ts) VALUES ('deleted', ?)", base+i*60_000+5_000)
	}
	for i := int64(0); i < 30; i++ {
		ts := base + i*60_000
		_, _ = store.db.Exec("INSERT INTO metrics_history (node_id, ts) VALUES ('a', ?)", ts)
		if i < 10 || i > 14 {
			_, _ = store.db.Exec("INSERT INTO metrics_history (node_id, ts) VALUES ('b', ?)", ts)
		}
		ok := 1
		if i == 6 || i == 12 { // two separate failed probes, each followed by a recovery
			ok = 0
		}
		if i%2 == 0 {
			_, _ = store.db.Exec("INSERT INTO edge_probe_history (target_id, ts, ok) VALUES ('s', ?, ?)", ts, ok)
		}
	}
	if err := store.backfillAvailability(); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	read := func(kind, ref string) (up, down int64) {
		_ = store.db.QueryRow("SELECT COALESCE(SUM(up_secs),0), COALESCE(SUM(down_secs),0) FROM availability_daily WHERE kind=? AND ref_id=?", kind, ref).Scan(&up, &down)
		return
	}
	if up, down := read("node", "a"); up != 30*60 || down != 0 {
		t.Fatalf("a: up=%d down=%d", up, down)
	}
	if up, down := read("node", "b"); up != 25*60 || down != 300 {
		t.Fatalf("b: up=%d down=%d", up, down)
	}
	if up, down := read("site", "s"); up != 13*120 || down != 2*120 {
		t.Fatalf("site: up=%d down=%d", up, down)
	}
	var nodeIncidents, siteIncidents int
	_ = store.db.QueryRow("SELECT COUNT(*) FROM availability_incidents WHERE kind='node'").Scan(&nodeIncidents)
	_ = store.db.QueryRow("SELECT COUNT(*) FROM availability_incidents WHERE kind='site'").Scan(&siteIncidents)
	var deletedRows int
	_ = store.db.QueryRow("SELECT COUNT(*) FROM availability_daily WHERE ref_id='deleted'").Scan(&deletedRows)
	if deletedRows != 0 {
		t.Fatalf("rows of a deleted host were backfilled")
	}
	if nodeIncidents != 1 || siteIncidents != 2 {
		t.Fatalf("incidents: node=%d site=%d, want 1 and 2", nodeIncidents, siteIncidents)
	}
}

func TestFleetWideSilenceIsNotBlamedOnHosts(t *testing.T) {
	store := newTestStore(t)
	t0 := cst(t, "2026-11-30 09:00:00")
	ids := []string{"h1", "h2", "h3"}
	for _, id := range ids {
		insertTestNode(t, store, id, t0)
	}
	report := func(now int64, who ...string) {
		for _, id := range who {
			_, _ = store.db.Exec("UPDATE nodes SET last_seen_at = ? WHERE id = ?", now, id)
		}
	}
	now := t0
	step := func(who ...string) {
		now += nodeSampleSecs * 1000
		report(now, who...)
		if err := store.SampleNodeAvailability(now); err != nil {
			t.Fatalf("sample: %v", err)
		}
	}
	for i := 0; i < 6; i++ {
		step(ids...)
	}
	// This server loses its network for three minutes: nobody can report.
	for i := 0; i < 18; i++ {
		step()
	}
	// Hosts reconnect one after another over the next half minute.
	step("h1")
	step("h1", "h2")
	step("h1", "h2")
	step("h1", "h2", "h3")
	for i := 0; i < 3; i++ {
		step(ids...)
	}

	var incidents int
	_ = store.db.QueryRow("SELECT COUNT(*) FROM availability_incidents").Scan(&incidents)
	if incidents != 0 {
		t.Fatalf("fleet-wide silence produced %d incidents", incidents)
	}
	var down int64
	_ = store.db.QueryRow("SELECT COALESCE(SUM(down_secs), 0) FROM availability_daily").Scan(&down)
	if down != 0 {
		t.Fatalf("fleet-wide silence booked %d seconds of downtime", down)
	}
}

func TestOutageStillRecordedBesideADeadHost(t *testing.T) {
	store := newTestStore(t)
	t0 := cst(t, "2026-11-30 09:00:00")
	insertTestNode(t, store, "dead", t0-10*60_000)
	insertTestNode(t, store, "live", t0)
	now := t0
	step := func(liveReports bool) {
		now += nodeSampleSecs * 1000
		if liveReports {
			_, _ = store.db.Exec("UPDATE nodes SET last_seen_at = ? WHERE id = 'live'", now)
		}
		if err := store.SampleNodeAvailability(now); err != nil {
			t.Fatalf("sample: %v", err)
		}
	}
	// "dead" gets its incident opened while "live" is healthy.
	for i := 0; i < 3; i++ {
		step(true)
	}
	// Now "live" drops for two minutes. With "dead" already in an incident this is not a
	// fleet-wide silence and has to be recorded.
	for i := 0; i < 12; i++ {
		step(false)
	}
	step(true)

	var count int
	_ = store.db.QueryRow("SELECT COUNT(*) FROM availability_incidents WHERE ref_id='live' AND end_ts > 0").Scan(&count)
	if count != 1 {
		t.Fatalf("live host should have one closed incident, got %d", count)
	}
	var down int64
	_ = store.db.QueryRow("SELECT down_secs FROM availability_daily WHERE ref_id='live'").Scan(&down)
	if down != 120 {
		t.Fatalf("live host down seconds = %d, want 120", down)
	}
}

func TestSilenceSharedByEveryHostIsExcludedFromBackfill(t *testing.T) {
	// Three hosts are all cut over to a new server at about the same time, each a few seconds apart.
	base := cst(t, "2026-11-28 00:30:00")
	samples := map[string][]int64{}
	offsets := map[string]int64{"a": 0, "b": 18_000, "c": 23_000}
	for id, off := range offsets {
		for i := int64(0); i < 60; i++ {
			if i >= 30 && i < 37 {
				continue
			}
			samples[id] = append(samples[id], base+off+i*60_000)
		}
	}
	// A fourth host is added later and reports throughout its own life.
	for i := int64(50); i < 60; i++ {
		samples["late"] = append(samples["late"], base+i*60_000)
	}
	got := deriveNodeAvailability(samples)
	for id := range samples {
		if n := len(got.incidents[id]); n != 0 {
			t.Fatalf("%s: shared silence became %d incident(s)", id, n)
		}
	}
}
