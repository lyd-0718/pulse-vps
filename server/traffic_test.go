package main

import (
	"bytes"
	"encoding/json"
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
}
