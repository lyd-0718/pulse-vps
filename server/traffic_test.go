package main

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestTrafficCycleTimeHelpers(t *testing.T) {
	// 2026-12-31 23:30:00 +08:00 == 2026-12-31 15:30:00 UTC
	tDec := time.Date(2026, 12, 31, 15, 30, 0, 0, time.UTC)
	if got := trafficCycleKey(tDec); got != "2026-12" {
		t.Fatalf("expected 2026-12, got %s", got)
	}
	if got := trafficDayKey(tDec); got != "2026-12-31" {
		t.Fatalf("expected 2026-12-31, got %s", got)
	}
	wantNext := time.Date(2027, 1, 1, 0, 0, 0, 0, cstLocation).Unix()
	if got := nextTrafficResetUnix(tDec); got != wantNext {
		t.Fatalf("expected reset unix %d, got %d", wantNext, got)
	}

	// 2027-01-01 00:05:00 +08:00 == 2026-12-31 16:05:00 UTC (rolls over to 2027-01 in Beijing time!)
	tJan := time.Date(2026, 12, 31, 16, 5, 0, 0, time.UTC)
	if got := trafficCycleKey(tJan); got != "2027-01" {
		t.Fatalf("expected 2027-01 at 00:05 CST, got %s", got)
	}
}

func TestStatsListenValidation(t *testing.T) {
	base := ProxySyncConfigDto{
		Enabled:     true,
		ServiceName: "sing-box",
		SingBoxBin:  "/usr/bin/sing-box",
		ConfigPath:  "/etc/sing-box/config.json",
		InboundTag:  "anytls-443",
	}
	if _, err := ValidateAndNormalizeProxySyncConfig(base); err != nil {
		t.Fatalf("empty statsListen should be allowed: %v", err)
	}
	okCfg := base
	okCfg.StatsListen = "127.0.0.1:10085"
	if _, err := ValidateAndNormalizeProxySyncConfig(okCfg); err != nil {
		t.Fatalf("loopback statsListen should be allowed: %v", err)
	}
	offCfg := base
	offCfg.StatsListen = " OFF "
	normOff, err := ValidateAndNormalizeProxySyncConfig(offCfg)
	if err != nil {
		t.Fatalf("statsListen=off should be allowed: %v", err)
	}
	if normOff.StatsListen != "off" {
		t.Fatalf("expected statsListen normalized to \"off\", got %q", normOff.StatsListen)
	}
	badCfg := base
	badCfg.StatsListen = "0.0.0.0:10085"
	if _, err := ValidateAndNormalizeProxySyncConfig(badCfg); err == nil {
		t.Fatalf("expected non-loopback statsListen 0.0.0.0:10085 to be rejected")
	}
}

func TestTrafficAccountingQuotaEnforcementAndWorkerSync(t *testing.T) {
	var (
		mu             sync.Mutex
		syncedProfiles []map[string]any
	)
	workerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/internal/roles":
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"managed": true,
				"roles": []SubRoleDto{
					{ID: "admin_full", Name: "管理员", HasRestricted: true},
					{ID: "member_basic", Name: "基础员工", HasRestricted: false},
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/internal/profiles":
			var body struct {
				Profiles []map[string]any `json:"profiles"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			syncedProfiles = body.Profiles
			mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(body.Profiles), "hash": "w-usage-hash"})
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false})
		}
	}))
	defer workerSrv.Close()

	srv, handler, adminTok := newTestServerWithMocks(t, nil, workerSrv)

	// Verify defaults: 500 GB default quota, enforce OFF (red warning only, no cutoff)
	if got := srv.store.DefaultMemberQuotaGB(); got != 500 {
		t.Fatalf("expected default quota 500 GB, got %v", got)
	}
	if srv.store.QuotaEnforceEnabled() {
		t.Fatalf("expected quota_enforce_enabled to default to false")
	}

	nodeID, nodeTok := createTestNode(t, handler, adminTok, "dmit-us")
	configureNodeProxySync(t, handler, adminTok, nodeID, ProxySyncConfigDto{
		Enabled:          true,
		ServiceName:      "sing-box@anytls",
		SingBoxBin:       "/usr/bin/sing-box",
		ConfigPath:       "/etc/sing-box/anytls.json",
		InboundTag:       "anytls-443",
		ManageRes:        true,
		ResOutboundTag:   "socks-us-res",
		ResSniffAuthRule: true,
	})

	createMember := func(payload map[string]any) MemberDto {
		b, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/members", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("create member failed: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Member MemberDto `json:"member"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Member
	}

	// Default member (-1 -> 500 GB), custom 2 GB member, unlimited (0 GB) member
	mDefault := createMember(map[string]any{"name": "Default500", "roleId": "member_basic"})
	mSmall := createMember(map[string]any{"name": "Small2G", "roleId": "admin_full", "quotaGb": 2})
	mUnlimited := createMember(map[string]any{"name": "UnlimitedBoss", "roleId": "admin_full", "quotaGb": 0})

	if mDefault.Traffic == nil || mDefault.Traffic.EffectiveQuotaGb != 500 || mDefault.Traffic.QuotaBytes != 500*bytesPerGiB {
		t.Fatalf("unexpected default member traffic dto: %+v", mDefault.Traffic)
	}
	if mSmall.Traffic == nil || mSmall.Traffic.EffectiveQuotaGb != 2 || mSmall.Traffic.QuotaBytes != 2*bytesPerGiB {
		t.Fatalf("unexpected small member traffic dto: %+v", mSmall.Traffic)
	}
	if mUnlimited.Traffic == nil || mUnlimited.Traffic.EffectiveQuotaGb != 0 || mUnlimited.Traffic.RemainingBytes != -1 {
		t.Fatalf("unexpected unlimited member traffic dto: %+v", mUnlimited.Traffic)
	}

	fetchUsers := func() AgentProxyUsersResponse {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/proxy-users", nil)
		req.Header.Set("Authorization", "Bearer "+nodeTok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/agent/proxy-users failed: %d %s", rec.Code, rec.Body.String())
		}
		var out AgentProxyUsersResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	// Verify StatsListen defaults to 127.0.0.1:10085 automatically
	initUsers := fetchUsers()
	if initUsers.StatsListen != defaultStatsListen {
		t.Fatalf("expected default statsListen %q, got %q", defaultStatsListen, initUsers.StatsListen)
	}
	if len(initUsers.StdUsers) != 3 || len(initUsers.ResUsers) != 2 {
		t.Fatalf("expected 3 std + 2 res users initially, got %d/%d", len(initUsers.StdUsers), len(initUsers.ResUsers))
	}

	// Send traffic batch exceeding mSmall's 2 GiB quota (1.5 GiB std + 1.0 GiB res = 2.5 GiB)
	// plus unmanaged entries ("in-socks", "corp-ecs") that must be ignored!
	batch := &UserTrafficBatch{
		BatchID:    "batch-001",
		CapturedAt: time.Now().UnixMilli(),
		Entries: []UserTrafficDelta{
			{ProxyUser: mSmall.ProxyUser, StdUp: 512 * 1024 * 1024, StdDown: 1024 * 1024 * 1024, ResUp: 256 * 1024 * 1024, ResDown: 768 * 1024 * 1024},
			{ProxyUser: mUnlimited.ProxyUser, StdDown: 10 * bytesPerGiB},
			{ProxyUser: "in-socks", StdDown: 99 * bytesPerGiB},
			{ProxyUser: "corp-ecs", StdDown: 99 * bytesPerGiB},
		},
	}
	rep1 := postAgentReport(t, handler, nodeTok, AgentReportPayload{Uptime: 10, UserTrafficBatch: batch})
	if rep1["ackTrafficBatchId"] != "batch-001" {
		t.Fatalf("expected ackTrafficBatchId=batch-001, got %v", rep1["ackTrafficBatchId"])
	}

	// Re-deliver exact same batch (simulate network retry): must be deduplicated (NO double-counting!)
	repDup := postAgentReport(t, handler, nodeTok, AgentReportPayload{Uptime: 12, UserTrafficBatch: batch})
	if repDup["ackTrafficBatchId"] != "batch-001" {
		t.Fatalf("duplicate batch must still be acked, got %v", repDup["ackTrafficBatchId"])
	}

	// Inspect /api/members -> mSmall should have exactly 2.5 GiB, Exceeded=true, Enforced=false
	getMembers := func() MembersListResponse {
		req := httptest.NewRequest(http.MethodGet, "/api/members", nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/members failed: %d %s", rec.Code, rec.Body.String())
		}
		var resp MembersListResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return resp
	}

	list1 := getMembers()
	var smallDto, unlimDto MemberDto
	for _, m := range list1.Members {
		if m.ID == mSmall.ID {
			smallDto = m
		}
		if m.ID == mUnlimited.ID {
			unlimDto = m
		}
	}
	wantSmallBytes := int64(2560 * 1024 * 1024)
	if smallDto.Traffic == nil || smallDto.Traffic.UsedBytes != wantSmallBytes {
		t.Fatalf("expected mSmall used=%d (deduplicated!), got %+v", wantSmallBytes, smallDto.Traffic)
	}
	if !smallDto.Traffic.Exceeded || smallDto.Traffic.Enforced {
		t.Fatalf("expected Exceeded=true Enforced=false when enforce switch is OFF, got %+v", smallDto.Traffic)
	}
	if unlimDto.Traffic == nil || unlimDto.Traffic.UsedBytes != 10*bytesPerGiB || unlimDto.Traffic.Exceeded {
		t.Fatalf("unlimited member must never exceed: %+v", unlimDto.Traffic)
	}

	// With enforce OFF, mSmall MUST STILL be present in /api/agent/proxy-users (no cutoff!)
	usersSoft := fetchUsers()
	if len(usersSoft.StdUsers) != 3 || len(usersSoft.ResUsers) != 2 {
		t.Fatalf("soft mode must NOT cut off exceeded member! std=%d res=%d", len(usersSoft.StdUsers), len(usersSoft.ResUsers))
	}

	// Verify /api/me returns live traffic for mSmall
	{
		memTok, _ := srv.auth.SignMemberToken(mSmall.ID, 1, time.Hour)
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.AddCookie(&http.Cookie{Name: memberSessionCookie, Value: memTok})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/me failed: %d", rec.Code)
		}
		var me MeResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &me)
		if me.Member == nil || me.Member.Traffic == nil || me.Member.Traffic.UsedBytes != wantSmallBytes || !me.Member.Traffic.Exceeded {
			t.Fatalf("/api/me missing expected traffic: %+v", me.Member)
		}
	}

	// Toggle quotaEnforce ON via PUT /api/members/settings -> mSmall must be cut off immediately!
	{
		b, _ := json.Marshal(map[string]any{"quotaEnforce": true})
		req := httptest.NewRequest(http.MethodPut, "/api/members/settings", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("enable quotaEnforce failed: %d %s", rec.Code, rec.Body.String())
		}
	}
	usersHard := fetchUsers()
	if len(usersHard.StdUsers) != 2 || len(usersHard.ResUsers) != 1 {
		t.Fatalf("hard enforce must remove exceeded member from both std and res! std=%+v res=%+v", usersHard.StdUsers, usersHard.ResUsers)
	}
	for _, u := range usersHard.StdUsers {
		if u.Name == mSmall.ProxyUser {
			t.Fatalf("exceeded member %s still present in stdUsers under hard enforce", mSmall.ProxyUser)
		}
	}
	if usersHard.Hash == usersSoft.Hash {
		t.Fatalf("expected proxySync hash to change when hard enforce cuts off a member")
	}

	// Verify GET /api/members/{id}/traffic returns monthly + daily rows
	{
		req := httptest.NewRequest(http.MethodGet, "/api/members/"+mSmall.ID+"/traffic", nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/members/{id}/traffic failed: %d %s", rec.Code, rec.Body.String())
		}
		var detail struct {
			Current *MemberTrafficDto        `json:"current"`
			Monthly []MemberTrafficMonthlyRow `json:"monthly"`
			Daily   []MemberTrafficDailyRow   `json:"daily"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &detail)
		if detail.Current == nil || !detail.Current.Enforced || len(detail.Monthly) != 1 || len(detail.Daily) != 1 {
			t.Fatalf("unexpected traffic detail: %+v", detail)
		}
	}

	// Reset mSmall's current-month traffic -> must immediately restore them in /api/agent/proxy-users AND sync Worker!
	{
		req := httptest.NewRequest(http.MethodPost, "/api/members/"+mSmall.ID+"/reset-traffic", nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("reset-traffic failed: %d %s", rec.Code, rec.Body.String())
		}
	}
	usersRestored := fetchUsers()
	if len(usersRestored.StdUsers) != 3 || len(usersRestored.ResUsers) != 2 {
		t.Fatalf("reset-traffic must immediately restore member! std=%d res=%d", len(usersRestored.StdUsers), len(usersRestored.ResUsers))
	}

	// Verify Worker payload carries personal usage object (total = 500 GiB for mDefault, 2 GiB for mSmall, 0 for mUnlimited)
	mu.Lock()
	snapshot := append([]map[string]any(nil), syncedProfiles...)
	mu.Unlock()
	if len(snapshot) != 3 {
		t.Fatalf("expected 3 synced profiles on Worker, got %d", len(snapshot))
	}
	for _, p := range snapshot {
		uMap, ok := p["usage"].(map[string]any)
		if !ok {
			t.Fatalf("profile missing usage payload: %+v", p)
		}
		switch p["id"] {
		case mDefault.ID:
			if int64(uMap["total"].(float64)) != 500*bytesPerGiB {
				t.Fatalf("mDefault worker total mismatch: %+v", uMap)
			}
		case mSmall.ID:
			if int64(uMap["total"].(float64)) != 2*bytesPerGiB || int64(uMap["down"].(float64)) != 0 {
				t.Fatalf("mSmall worker usage after reset mismatch: %+v", uMap)
			}
		case mUnlimited.ID:
			if int64(uMap["total"].(float64)) != 0 || int64(uMap["down"].(float64)) != 10*bytesPerGiB {
				t.Fatalf("mUnlimited worker usage mismatch: %+v", uMap)
			}
		}
	}
}

func TestUsageSyncThrottler(t *testing.T) {
	th := NewUsageSyncThrottler()
	t0 := time.Date(2026, 12, 9, 12, 0, 0, 0, cstLocation)
	th.RecordSynced("2026-12", map[string]int64{"m1": 0}, t0)

	// Small 100 MB increment after 40 min -> below 1 GiB threshold -> no sync
	smallMap := map[string]memberTrafficRaw{"m1": {StdDown: 100 * 1024 * 1024}}
	if th.ShouldSync("2026-12", smallMap, false, t0.Add(40*time.Minute)) {
		t.Fatalf("should not sync for <1 GiB delta")
	}

	// Large 2 GiB increment after 10 min -> within 30 min cooldown -> no sync
	bigMap := map[string]memberTrafficRaw{"m1": {StdDown: 2 * bytesPerGiB}}
	if th.ShouldSync("2026-12", bigMap, false, t0.Add(10*time.Minute)) {
		t.Fatalf("should not sync within 30 min cooldown")
	}

	// Large 2 GiB increment after 31 min -> triggers sync!
	if !th.ShouldSync("2026-12", bigMap, false, t0.Add(31*time.Minute)) {
		t.Fatalf("expected sync after >=1 GiB delta and >=30 min")
	}

	// Cycle rollover immediately triggers sync regardless of cooldown
	if !th.ShouldSync("2027-01", smallMap, false, t0.Add(32*time.Minute)) {
		t.Fatalf("expected immediate sync on cycle rollover")
	}

	// Unlimited members must NEVER trigger throttled KV sync even with huge deltas
	th2 := NewUsageSyncThrottler()
	th2.RecordSynced("2026-12", map[string]int64{"u1": 0, "m1": 0}, t0)
	unlimBigMap := map[string]memberTrafficRaw{
		"u1": {StdDown: 50 * bytesPerGiB, Unlimited: true},
		"m1": {StdDown: 100 * 1024 * 1024, Unlimited: false},
	}
	if th2.ShouldSync("2026-12", unlimBigMap, false, t0.Add(45*time.Minute)) {
		t.Fatalf("unlimited member traffic must NOT trigger Worker KV sync")
	}

	// ReadyForCheck skips SQLite inside 30m cooldown and preserves newlyExceeded inside 1m cooldown
	th3 := NewUsageSyncThrottler()
	th3.RecordSynced("2026-12", map[string]int64{"m1": 0}, t0)
	if th3.ReadyForCheck("2026-12", false, t0.Add(10*time.Second)) {
		t.Fatalf("ReadyForCheck should return false inside 30m cooldown with no exceeded")
	}
	// Member B exceeds at t0+20s (inside 1m cooldown): deferred via pendingExceededAt
	if th3.ReadyForCheck("2026-12", true, t0.Add(20*time.Second)) {
		t.Fatalf("ReadyForCheck should wait during 1m cooldown even when newlyExceeded=true")
	}
	if th3.ReadyForCheck("2026-12", false, t0.Add(45*time.Second)) {
		t.Fatalf("ReadyForCheck should still wait before 1m elapses")
	}
	if th3.HasPendingExceeded(t0.Add(45 * time.Second)) {
		t.Fatalf("HasPendingExceeded should be false before 1m cooldown ends")
	}
	// Once 1m elapses (t0+61s), ReadyForCheck + HasPendingExceeded + ShouldSync all fire even with newlyExceeded=false and <1 GiB delta!
	if !th3.ReadyForCheck("2026-12", false, t0.Add(61*time.Second)) {
		t.Fatalf("ReadyForCheck must fire deferred pendingExceeded after 1m")
	}
	if !th3.HasPendingExceeded(t0.Add(61 * time.Second)) {
		t.Fatalf("HasPendingExceeded must be true after 1m cooldown")
	}
	if !th3.ShouldSync("2026-12", smallMap, false, t0.Add(61*time.Second)) {
		t.Fatalf("ShouldSync must fire deferred pendingExceeded after 1m")
	}
	// Immediately after firing, cooldown resets and pendingExceeded is cleared
	if th3.ReadyForCheck("2026-12", false, t0.Add(62*time.Second)) {
		t.Fatalf("ReadyForCheck should be false immediately after pendingExceeded synced")
	}
}

func TestStatsListenOffSendsEmptyToAgent(t *testing.T) {
	_, handler, adminTok := newTestServerWithMocks(t, nil, nil)
	nodeID, nodeTok := createTestNode(t, handler, adminTok, "no-v2ray-vps")
	configureNodeProxySync(t, handler, adminTok, nodeID, ProxySyncConfigDto{
		Enabled:     true,
		ServiceName: "sing-box",
		SingBoxBin:  "/usr/bin/sing-box",
		ConfigPath:  "/etc/sing-box/config.json",
		InboundTag:  "anytls-443",
		StatsListen: "OFF",
	})

	req := httptest.NewRequest(http.MethodGet, "/api/agent/proxy-users", nil)
	req.Header.Set("Authorization", "Bearer "+nodeTok)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/agent/proxy-users failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp AgentProxyUsersResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode proxy users: %v", err)
	}
	if resp.StatsListen != "" {
		t.Fatalf("expected StatsListen=\"\" when configured \"off\", got %q", resp.StatsListen)
	}
}

func TestIngestTrafficOverflowSafetyAndBatchCap(t *testing.T) {
	srv, handler, adminTok := newTestServerWithMocks(t, nil, nil)
	nodeID, _ := createTestNode(t, handler, adminTok, "edge-node")

	b, _ := json.Marshal(map[string]any{"name": "TargetUser", "roleId": "member_basic"}) // default 500 GB quota
	req := httptest.NewRequest(http.MethodPost, "/api/members", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create member failed: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Member MemberDto `json:"member"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	mem := created.Member
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, cstLocation)

	// 1. Two entries whose sum would overflow signed int64 to negative!
	newly, added, err := srv.store.IngestUserTrafficBatch(nodeID, &UserTrafficBatch{
		BatchID:    "overflow-1",
		CapturedAt: now.UnixMilli(),
		Entries: []UserTrafficDelta{
			{ProxyUser: mem.ProxyUser, StdUp: math.MaxInt64},
			{ProxyUser: mem.ProxyUser, StdUp: 100},
		},
	}, now)
	if err != nil {
		t.Fatalf("IngestUserTrafficBatch overflow-1 failed: %v", err)
	}
	if added <= 0 || added > maxTrafficBatchUserDeltaBytes {
		t.Fatalf("expected positive clamped added <= %d, got %d", maxTrafficBatchUserDeltaBytes, added)
	}
	if len(newly) != 0 {
		t.Fatalf("single clamped 100 GiB batch must not exceed 500 GiB quota, got newly=%v", newly)
	}

	// 2. Single entry whose 4 fields sum would overflow signed int64!
	_, added2, err := srv.store.IngestUserTrafficBatch(nodeID, &UserTrafficBatch{
		BatchID:    "overflow-2",
		CapturedAt: now.UnixMilli(),
		Entries: []UserTrafficDelta{
			{ProxyUser: mem.ProxyUser, StdUp: math.MaxInt64 / 2, StdDown: math.MaxInt64 / 2, ResUp: 100, ResDown: 100},
		},
	}, now)
	if err != nil {
		t.Fatalf("IngestUserTrafficBatch overflow-2 failed: %v", err)
	}
	if added2 <= 0 || added2 > maxTrafficBatchUserDeltaBytes {
		t.Fatalf("expected positive clamped added2 <= %d, got %d", maxTrafficBatchUserDeltaBytes, added2)
	}

	row, _ := srv.store.GetMemberByID(mem.ID)
	dto, err := srv.store.LoadMemberTrafficDto(*row, now)
	if err != nil {
		t.Fatalf("LoadMemberTrafficDto failed: %v", err)
	}
	if dto.UsedBytes != added+added2 || dto.UsedBytes < 0 || dto.Exceeded {
		t.Fatalf("unexpected member traffic after clamped batches: %+v", dto)
	}

	// 3. SQLite saturation: pre-seed near MaxInt64 and ingest +100 -> must saturate at MaxInt64 (stay INTEGER, never float/wrap)
	cycleKey := trafficCycleKey(now)
	if _, err := srv.store.db.Exec(
		`UPDATE member_traffic_monthly SET std_up = ?, std_down = 0, res_up = 0, res_down = 0 WHERE member_id = ? AND cycle_key = ?`,
		int64(math.MaxInt64-50), mem.ID, cycleKey,
	); err != nil {
		t.Fatalf("seed near MaxInt64: %v", err)
	}
	if _, _, err := srv.store.IngestUserTrafficBatch(nodeID, &UserTrafficBatch{
		BatchID:    "sat-sql-1",
		CapturedAt: now.UnixMilli(),
		Entries:    []UserTrafficDelta{{ProxyUser: mem.ProxyUser, StdUp: 100}},
	}, now); err != nil {
		t.Fatalf("saturating SQLite update failed: %v", err)
	}
	dtoSat, err := srv.store.LoadMemberTrafficDto(*row, now)
	if err != nil {
		t.Fatalf("LoadMemberTrafficDto after saturation failed: %v", err)
	}
	if dtoSat.StdUp != math.MaxInt64 || dtoSat.UsedBytes != math.MaxInt64 {
		t.Fatalf("expected saturation at MaxInt64, got stdUp=%d used=%d", dtoSat.StdUp, dtoSat.UsedBytes)
	}
}

func TestDeleteMemberResetTrafficAndPruneOldHistory(t *testing.T) {
	srv, handler, adminTok := newTestServerWithMocks(t, nil, nil)
	nodeID, _ := createTestNode(t, handler, adminTok, "node-cleanup")

	createMem := func(name string, quota any) MemberDto {
		payload := map[string]any{"name": name, "roleId": "member_basic"}
		if quota != nil {
			payload["quotaGb"] = quota
		}
		b, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/members", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("create member %s failed: %d %s", name, rec.Code, rec.Body.String())
		}
		var out struct {
			Member MemberDto `json:"member"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Member
	}

	mKeep := createMem("KeepUser", 500)
	mDel := createMem("DeleteUser", 500)
	mUnlim := createMem("UnlimUser", 0)

	now := time.Now()
	curCycle := trafficCycleKey(now)
	prevDay := now.In(cstLocation).AddDate(0, -1, 0).Format("2006-01-02")

	// Seed current-month traffic for all 3 members + a previous-month daily row for mKeep
	if _, _, err := srv.store.IngestUserTrafficBatch(nodeID, &UserTrafficBatch{
		BatchID:    "cleanup-b1",
		CapturedAt: now.UnixMilli(),
		Entries: []UserTrafficDelta{
			{ProxyUser: mKeep.ProxyUser, StdDown: 2 * bytesPerGiB},
			{ProxyUser: mDel.ProxyUser, StdDown: 3 * bytesPerGiB},
			{ProxyUser: mUnlim.ProxyUser, StdDown: 4 * bytesPerGiB},
		},
	}, now); err != nil {
		t.Fatalf("ingest failed: %v", err)
	}
	if _, err := srv.store.db.Exec(
		`INSERT INTO member_traffic_daily (member_id, day_key, std_bytes, res_bytes) VALUES (?, ?, ?, 0)`,
		mKeep.ID, prevDay, 500*1024*1024,
	); err != nil {
		t.Fatalf("seed prev month daily: %v", err)
	}

	// Verify LoadCycleTrafficMap marks mUnlim as Unlimited=true and excludes orphan rows
	if _, err := srv.store.db.Exec(
		`INSERT INTO member_traffic_monthly (member_id, cycle_key, std_up, std_down, res_up, res_down, updated_at) VALUES ('ghost_orphan', ?, 0, ?, 0, 0, ?)`,
		curCycle, 5*bytesPerGiB, now.UnixMilli(),
	); err != nil {
		t.Fatalf("seed orphan row: %v", err)
	}
	tmap, err := srv.store.LoadCycleTrafficMap(curCycle)
	if err != nil {
		t.Fatalf("LoadCycleTrafficMap failed: %v", err)
	}
	if _, hasOrphan := tmap["ghost_orphan"]; hasOrphan {
		t.Fatalf("LoadCycleTrafficMap INNER JOIN must exclude orphan member rows")
	}
	if !tmap[mUnlim.ID].Unlimited || tmap[mKeep.ID].Unlimited {
		t.Fatalf("unexpected Unlimited flags: unlim=%+v keep=%+v", tmap[mUnlim.ID], tmap[mKeep.ID])
	}

	// Reset mKeep current-month traffic -> must clear current-month daily rows AND keep previous-month daily rows!
	{
		req := httptest.NewRequest(http.MethodPost, "/api/members/"+mKeep.ID+"/reset-traffic", nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("reset-traffic failed: %d %s", rec.Code, rec.Body.String())
		}
		monthly, daily, err := srv.store.LoadMemberTrafficHistory(mKeep.ID, 60)
		if err != nil {
			t.Fatalf("LoadMemberTrafficHistory failed: %v", err)
		}
		if len(monthly) != 1 || monthly[0].UsedBytes != 0 {
			t.Fatalf("expected reset monthly usedBytes=0, got %+v", monthly)
		}
		if len(daily) != 1 || daily[0].DayKey != prevDay {
			t.Fatalf("expected current-month daily cleared and prev-month (%s) kept, got %+v", prevDay, daily)
		}
	}

	// Delete mDel -> must delete BOTH member_traffic_monthly and member_traffic_daily rows in same tx!
	{
		req := httptest.NewRequest(http.MethodDelete, "/api/members/"+mDel.ID, nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("DELETE member failed: %d %s", rec.Code, rec.Body.String())
		}
		var mCnt, dCnt int
		_ = srv.store.db.QueryRow(`SELECT COUNT(*) FROM member_traffic_monthly WHERE member_id = ?`, mDel.ID).Scan(&mCnt)
		_ = srv.store.db.QueryRow(`SELECT COUNT(*) FROM member_traffic_daily WHERE member_id = ?`, mDel.ID).Scan(&dCnt)
		if mCnt != 0 || dCnt != 0 {
			t.Fatalf("DELETE member must purge traffic tables, got monthly=%d daily=%d", mCnt, dCnt)
		}
	}

	// PruneOldHistory -> prunes daily >180d and monthly >18m while keeping recent rows
	fixedNow := time.Date(2026, 12, 15, 10, 0, 0, 0, cstLocation)
	oldDay := fixedNow.AddDate(0, 0, -181).Format("2006-01-02")  // 2026-06-17 -> pruned
	keepDay := fixedNow.AddDate(0, 0, -179).Format("2006-01-02") // 2026-06-19 -> kept
	oldMonth := "2025-05"                                        // 19 months before 2026-12 -> pruned
	keepMonth := "2025-06"                                       // 18 months before 2026-12 -> kept

	_, _ = srv.store.db.Exec(`INSERT OR REPLACE INTO member_traffic_daily (member_id, day_key, std_bytes, res_bytes) VALUES (?, ?, 100, 0), (?, ?, 200, 0)`,
		mKeep.ID, oldDay, mKeep.ID, keepDay)
	_, _ = srv.store.db.Exec(`INSERT OR REPLACE INTO member_traffic_monthly (member_id, cycle_key, std_up, std_down, res_up, res_down, updated_at) VALUES (?, ?, 100, 0, 0, 0, 1), (?, ?, 200, 0, 0, 0, 1)`,
		mKeep.ID, oldMonth, mKeep.ID, keepMonth)
	_, _ = srv.store.db.Exec(`INSERT OR REPLACE INTO member_traffic_batches (node_id, batch_id, created_at) VALUES (?, 'old-b', ?), (?, 'fresh-b', ?)`,
		nodeID, fixedNow.Add(-25*time.Hour).UnixMilli(), nodeID, fixedNow.Add(-1*time.Hour).UnixMilli())

	if err := srv.store.pruneOldHistoryAt(fixedNow); err != nil {
		t.Fatalf("pruneOldHistoryAt failed: %v", err)
	}

	var cnt int
	_ = srv.store.db.QueryRow(`SELECT COUNT(*) FROM member_traffic_daily WHERE member_id = ? AND day_key = ?`, mKeep.ID, oldDay).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("expected old daily row (%s) to be pruned", oldDay)
	}
	_ = srv.store.db.QueryRow(`SELECT COUNT(*) FROM member_traffic_daily WHERE member_id = ? AND day_key = ?`, mKeep.ID, keepDay).Scan(&cnt)
	if cnt != 1 {
		t.Fatalf("expected recent daily row (%s) to be kept", keepDay)
	}
	_ = srv.store.db.QueryRow(`SELECT COUNT(*) FROM member_traffic_monthly WHERE member_id = ? AND cycle_key = ?`, mKeep.ID, oldMonth).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("expected old monthly row (%s) to be pruned", oldMonth)
	}
	_ = srv.store.db.QueryRow(`SELECT COUNT(*) FROM member_traffic_monthly WHERE member_id = ? AND cycle_key = ?`, mKeep.ID, keepMonth).Scan(&cnt)
	if cnt != 1 {
		t.Fatalf("expected 18-month boundary monthly row (%s) to be kept", keepMonth)
	}
	_ = srv.store.db.QueryRow(`SELECT COUNT(*) FROM member_traffic_batches WHERE batch_id = 'old-b'`).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("expected expired batch dedup row to be pruned")
	}
	_ = srv.store.db.QueryRow(`SELECT COUNT(*) FROM member_traffic_batches WHERE batch_id = 'fresh-b'`).Scan(&cnt)
	if cnt != 1 {
		t.Fatalf("expected fresh batch dedup row to be kept")
	}
}
