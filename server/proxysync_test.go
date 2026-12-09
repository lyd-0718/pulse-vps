package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func createTestNode(t *testing.T, handler http.Handler, adminTok, name string) (string, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"name": name})
	req := httptest.NewRequest(http.MethodPost, "/api/nodes", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create node failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Node     NodeDto `json:"node"`
		RawToken string  `json:"rawToken"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode node resp: %v", err)
	}
	return resp.Node.ID, resp.RawToken
}

func configureNodeProxySync(t *testing.T, handler http.Handler, adminTok, nodeID string, cfg ProxySyncConfigDto) {
	t.Helper()
	body, _ := json.Marshal(cfg)
	req := httptest.NewRequest(http.MethodPut, "/api/nodes/"+nodeID+"/proxy-sync", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("configure proxy-sync failed: %d %s", rec.Code, rec.Body.String())
	}
}

func postAgentReport(t *testing.T, handler http.Handler, nodeToken string, payload AgentReportPayload) map[string]any {
	t.Helper()
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/agent/report", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+nodeToken)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("agent report failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode report resp: %v", err)
	}
	return resp
}

func TestProxySyncLeastPrivilegeAndLifecycle(t *testing.T) {
	// Mock cf-sub-worker with roles + batch hits
	var hitOverride map[string][]SubHitDto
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
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": 2, "hash": "w-hash"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/internal/hits":
			if hitOverride == nil {
				hitOverride = map[string][]SubHitDto{}
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hits": hitOverride})
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false})
		}
	}))
	defer workerSrv.Close()

	srv, handler, adminTok := newTestServerWithMocks(t, nil, workerSrv)

	nodeUnconfID, nodeUnconfTok := createTestNode(t, handler, adminTok, "unconfigured-vps")
	_ = nodeUnconfID
	nodeDmitID, nodeDmitTok := createTestNode(t, handler, adminTok, "dmit-us")
	nodeHKID, nodeHKTok := createTestNode(t, handler, adminTok, "hk-cn2")

	// Unconfigured node must get 403 on /api/agent/proxy-users and no proxySyncHash in report
	{
		req := httptest.NewRequest(http.MethodGet, "/api/agent/proxy-users", nil)
		req.Header.Set("Authorization", "Bearer "+nodeUnconfTok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for unconfigured node, got %d", rec.Code)
		}
		rep := postAgentReport(t, handler, nodeUnconfTok, AgentReportPayload{Uptime: 100})
		if _, has := rep["proxySyncHash"]; has {
			t.Fatalf("unconfigured node must not receive proxySyncHash: %v", rep)
		}
	}

	// Configure dmit (manageRes=true) and hk-vpn (manageRes=false)
	configureNodeProxySync(t, handler, adminTok, nodeDmitID, ProxySyncConfigDto{
		Enabled:          true,
		ServiceName:      "sing-box@anytls",
		SingBoxBin:       "/usr/bin/sing-box",
		ConfigPath:       "/etc/sing-box/anytls.json",
		InboundTag:       "anytls-443",
		ManageRes:        true,
		ResOutboundTag:   "socks-us-res",
		ResSniffAuthRule: true,
		LegacyStdUsers:   []string{"dmit"},
		LegacyResUsers:   []string{"exit47"},
		StaggerSec:       0,
	})
	configureNodeProxySync(t, handler, adminTok, nodeHKID, ProxySyncConfigDto{
		Enabled:        true,
		ServiceName:    "hk-anytls",
		SingBoxBin:     "/opt/hk-anytls/sing-box",
		ConfigPath:     "/etc/hk-anytls/config.json",
		InboundTag:     "hk-anytls",
		ManageRes:      false,
		LegacyStdUsers: []string{"hk-user-01"},
		LegacyResUsers: []string{"should-be-stripped"},
		StaggerSec:     10,
	})

	// Create 1 restricted member and 1 basic member
	createMember := func(name, roleID string) MemberDto {
		b, _ := json.Marshal(map[string]any{"name": name, "roleId": roleID})
		req := httptest.NewRequest(http.MethodPost, "/api/members", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("create member %s failed: %d %s", name, rec.Code, rec.Body.String())
		}
		// Ensure raw response NEVER leaks plaintext proxy passwords
		if strings.Contains(rec.Body.String(), "proxyPassStd") || strings.Contains(rec.Body.String(), "proxyPassRes") {
			t.Fatalf("member API must never return plaintext proxy passwords: %s", rec.Body.String())
		}
		var out struct {
			Member MemberDto `json:"member"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Member
	}

	adminMem := createMember("Boss", "admin_full")
	basicMem := createMember("Alice", "member_basic")

	if adminMem.ProxyUser == "" || !adminMem.HasProxyPassStd || !adminMem.HasProxyPassRes {
		t.Fatalf("expected restricted member to have std+res creds: %+v", adminMem)
	}
	if basicMem.ProxyUser == "" || !basicMem.HasProxyPassStd || basicMem.HasProxyPassRes {
		t.Fatalf("expected basic member to have std-only creds: %+v", basicMem)
	}

	fetchUsers := func(tok string) AgentProxyUsersResponse {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/proxy-users", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/agent/proxy-users failed: %d %s", rec.Code, rec.Body.String())
		}
		var out AgentProxyUsersResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode proxy users: %v", err)
		}
		return out
	}

	dmitUsers := fetchUsers(nodeDmitTok)
	if len(dmitUsers.StdUsers) != 2 || len(dmitUsers.ResUsers) != 1 {
		t.Fatalf("dmit expected 2 std + 1 res, got std=%d res=%d", len(dmitUsers.StdUsers), len(dmitUsers.ResUsers))
	}
	if dmitUsers.ResUsers[0].Name != adminMem.ProxyUser+"_res" {
		t.Fatalf("unexpected res username: %s", dmitUsers.ResUsers[0].Name)
	}
	if !dmitUsers.ResSniffAuthRule || !dmitUsers.KeepLegacy {
		t.Fatalf("expected dmit ResSniffAuthRule=true & KeepLegacy=true: %+v", dmitUsers)
	}

	// Least-privilege: hk-vpn MUST NOT receive resUsers or legacyResUsers!
	hkUsers := fetchUsers(nodeHKTok)
	if len(hkUsers.StdUsers) != 2 || len(hkUsers.ResUsers) != 0 || len(hkUsers.LegacyResUsers) != 0 {
		t.Fatalf("hk-vpn leaked residential users! std=%d res=%d legacyRes=%v", len(hkUsers.StdUsers), len(hkUsers.ResUsers), hkUsers.LegacyResUsers)
	}

	// Rotate adminMem token -> must rotate BOTH std and res passwords!
	beforeAdminRow, _ := srv.store.GetMemberByID(adminMem.ID)
	{
		req := httptest.NewRequest(http.MethodPost, "/api/members/"+adminMem.ID+"/rotate-token", nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("rotate failed: %d %s", rec.Code, rec.Body.String())
		}
	}
	afterRotateRow, _ := srv.store.GetMemberByID(adminMem.ID)
	if afterRotateRow.proxyPassStd == beforeAdminRow.proxyPassStd || afterRotateRow.proxyPassRes == beforeAdminRow.proxyPassRes {
		t.Fatalf("rotate-token must rotate BOTH proxyPassStd and proxyPassRes")
	}

	// Downgrade adminMem from admin_full -> member_basic -> must strip proxyPassRes immediately
	{
		b, _ := json.Marshal(map[string]any{"roleId": "member_basic"})
		req := httptest.NewRequest(http.MethodPut, "/api/members/"+adminMem.ID, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("downgrade failed: %d %s", rec.Code, rec.Body.String())
		}
	}
	afterDowngrade := fetchUsers(nodeDmitTok)
	if len(afterDowngrade.ResUsers) != 0 {
		t.Fatalf("expected 0 resUsers after role downgrade, got %d", len(afterDowngrade.ResUsers))
	}

	// Disable basicMem -> immediately removed from stdUsers
	{
		b, _ := json.Marshal(map[string]any{"status": "disabled"})
		req := httptest.NewRequest(http.MethodPut, "/api/members/"+basicMem.ID, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("disable failed: %d %s", rec.Code, rec.Body.String())
		}
	}
	afterDisable := fetchUsers(nodeDmitTok)
	if len(afterDisable.StdUsers) != 1 || afterDisable.StdUsers[0].Name != adminMem.ProxyUser {
		t.Fatalf("disabled member still present in stdUsers: %+v", afterDisable.StdUsers)
	}

	// Verify maskPrivate hides proxySyncConfig and proxySyncStatus
	_ = srv.store.UpdateSettings(map[string]string{"public_access": "masked"})
	postAgentReport(t, handler, nodeDmitTok, AgentReportPayload{
		Uptime: 101,
		ProxySyncStatus: &ProxySyncStatusDto{
			State:       "ok",
			AppliedHash: afterDisable.Hash,
			AppliedAt:   time.Now().UnixMilli(),
			StdCount:    1,
			KeepLegacy:  true,
		},
	})
	bootMasked, err := srv.store.BuildBootstrap(false)
	if err != nil {
		t.Fatalf("BuildBootstrap masked: %v", err)
	}
	for _, n := range bootMasked.Nodes {
		if n.ProxySyncConfig != nil || n.ProxySyncStatus != nil {
			t.Fatalf("masked bootstrap must redact proxySyncConfig/Status: %+v", n)
		}
	}
	bootAdmin, err := srv.store.BuildBootstrap(true)
	if err != nil {
		t.Fatalf("BuildBootstrap admin: %v", err)
	}
	var sawDmitStatus bool
	for _, n := range bootAdmin.Nodes {
		if n.ID == nodeDmitID && n.ProxySyncConfig != nil && n.ProxySyncStatus != nil && n.ProxySyncStatus.State == "ok" {
			sawDmitStatus = true
		}
	}
	if !sawDmitStatus {
		t.Fatalf("admin bootstrap missing dmit proxySyncConfig/Status")
	}

	// Test backfill + stale member detection
	nowMs := time.Now().UnixMilli()
	_ = srv.store.UpdateSettings(map[string]string{"proxy_phase2_enabled_at": "1000000"})
	hitOverride = map[string][]SubHitDto{
		adminMem.ID: {{At: nowMs, UA: "Clash Verge/2.0"}},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/proxy-sync/status", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/proxy-sync/status failed: %d %s", rec.Code, rec.Body.String())
	}
	var overview ProxySyncOverviewDto
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if overview.ConfiguredNodes != 2 || overview.SyncedNodes != 1 || len(overview.StaleMembers) != 0 {
		t.Fatalf("unexpected overview: configured=%d synced=%d stale=%d", overview.ConfiguredNodes, overview.SyncedNodes, len(overview.StaleMembers))
	}
	// If adminMem's hit is older than phase2EnabledAt, adminMem must appear in staleMembers
	hitOverride[adminMem.ID] = []SubHitDto{{At: 500000, UA: "Shadowrocket/2.2"}}
	req2 := httptest.NewRequest(http.MethodGet, "/api/proxy-sync/status", nil)
	req2.Header.Set("Authorization", "Bearer "+adminTok)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	var overview2 ProxySyncOverviewDto
	_ = json.Unmarshal(rec2.Body.Bytes(), &overview2)
	if len(overview2.StaleMembers) != 1 || overview2.StaleMembers[0].ID != adminMem.ID {
		t.Fatalf("expected adminMem to be flagged stale, got: %+v", overview2.StaleMembers)
	}
}

func TestProxySyncDebounceStaggerAndUrgentBypass(t *testing.T) {
	srv, handler, adminTok := newTestServerWithMocks(t, nil, nil)
	fakeNow := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	srv.proxySync.nowFn = func() time.Time { return fakeNow }
	srv.proxySync.debounceDelay = 15 * time.Second

	nodeAID, nodeATok := createTestNode(t, handler, adminTok, "dmit")
	nodeBID, nodeBTok := createTestNode(t, handler, adminTok, "66yun")
	configureNodeProxySync(t, handler, adminTok, nodeAID, ProxySyncConfigDto{
		Enabled: true, ServiceName: "sing-box@anytls", SingBoxBin: "/usr/bin/sing-box",
		ConfigPath: "/etc/sing-box/anytls.json", InboundTag: "anytls-443",
		ManageRes: true, ResOutboundTag: "socks-us-res", StaggerSec: 0,
	})
	configureNodeProxySync(t, handler, adminTok, nodeBID, ProxySyncConfigDto{
		Enabled: true, ServiceName: "sing-box", SingBoxBin: "/usr/bin/sing-box",
		ConfigPath: "/etc/sing-box/config.json", InboundTag: "anytls-443",
		ManageRes: true, ResOutboundTag: "socks-us-res", StaggerSec: 15,
	})

	// Seed baseline hash on both nodes via initial heartbeat
	repA0 := postAgentReport(t, handler, nodeATok, AgentReportPayload{Uptime: 10})
	repB0 := postAgentReport(t, handler, nodeBTok, AgentReportPayload{Uptime: 10})
	hA0 := repA0["proxySyncHash"].(string)
	hB0 := repB0["proxySyncHash"].(string)
	if hA0 == "" || hB0 == "" {
		t.Fatalf("expected initial proxySyncHash on both nodes")
	}

	// Non-urgent batch/config change (MarkChanged(false)): respects 15s debounce + per-node stagger
	nowMs := fakeNow.UnixMilli()
	if _, err := srv.store.db.Exec(
		`INSERT INTO members (id, kind, name, status, role_id, sub_token, proxy_user, proxy_pass_std, created_at, updated_at)
		 VALUES ('mem-batch','human','BatchUser','active','member_basic','tok_batch_123456789012','u_batch111','batch_std_pass_1',?,?)`,
		nowMs, nowMs,
	); err != nil {
		t.Fatalf("insert batch member failed: %v", err)
	}
	srv.proxySync.MarkChanged(false)

	// At t+5s: BOTH nodes still held on previous hash (debounce = 15s)
	fakeNow = fakeNow.Add(5 * time.Second)
	if got := postAgentReport(t, handler, nodeATok, AgentReportPayload{Uptime: 15})["proxySyncHash"]; got != hA0 {
		t.Fatalf("node A released before debounce: got %v want %s", got, hA0)
	}
	if got := postAgentReport(t, handler, nodeBTok, AgentReportPayload{Uptime: 15})["proxySyncHash"]; got != hB0 {
		t.Fatalf("node B released before debounce: got %v want %s", got, hB0)
	}

	// At t+16s: node A (stagger=0) releases new hash, node B (stagger=15) still held until t+30s
	fakeNow = fakeNow.Add(11 * time.Second)
	hA1 := postAgentReport(t, handler, nodeATok, AgentReportPayload{Uptime: 26})["proxySyncHash"].(string)
	hBStill := postAgentReport(t, handler, nodeBTok, AgentReportPayload{Uptime: 26})["proxySyncHash"].(string)
	if hA1 == hA0 {
		t.Fatalf("node A should have released new hash after 15s debounce")
	}
	if hBStill != hB0 {
		t.Fatalf("node B should still be staggered until t+30s")
	}

	// At t+31s: node B releases too
	fakeNow = fakeNow.Add(15 * time.Second)
	hB1 := postAgentReport(t, handler, nodeBTok, AgentReportPayload{Uptime: 41})["proxySyncHash"].(string)
	if hB1 == hB0 {
		t.Fatalf("node B should have released after debounce+stagger")
	}

	// Instant sync on member creation (POST /api/members): bypasses debounce AND stagger at +0s!
	b, _ := json.Marshal(map[string]any{"name": "Bob", "roleId": "member_basic"})
	req := httptest.NewRequest(http.MethodPost, "/api/members", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("add member failed: %d", rec.Code)
	}
	var created struct {
		Member MemberDto `json:"member"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	hA2 := postAgentReport(t, handler, nodeATok, AgentReportPayload{Uptime: 42})["proxySyncHash"].(string)
	hB2 := postAgentReport(t, handler, nodeBTok, AgentReportPayload{Uptime: 42})["proxySyncHash"].(string)
	if hA2 == hA1 || hB2 == hB1 {
		t.Fatalf("new member creation must bypass debounce AND stagger immediately (A:%v==%v B:%v==%v)", hA2, hA1, hB2, hB1)
	}

	// Instant sync on role upgrade (member_basic -> admin_full mints proxy_pass_res): bypasses debounce AND stagger at +0s!
	upgBody, _ := json.Marshal(map[string]any{"roleId": "admin_full"})
	reqUpg := httptest.NewRequest(http.MethodPut, "/api/members/"+created.Member.ID, bytes.NewReader(upgBody))
	reqUpg.Header.Set("Authorization", "Bearer "+adminTok)
	reqUpg.Header.Set("Content-Type", "application/json")
	recUpg := httptest.NewRecorder()
	handler.ServeHTTP(recUpg, reqUpg)
	if recUpg.Code != http.StatusOK {
		t.Fatalf("upgrade role failed: %d", recUpg.Code)
	}

	hA3 := postAgentReport(t, handler, nodeATok, AgentReportPayload{Uptime: 43})["proxySyncHash"].(string)
	hB3 := postAgentReport(t, handler, nodeBTok, AgentReportPayload{Uptime: 43})["proxySyncHash"].(string)
	if hA3 == hA2 || hB3 == hB2 {
		t.Fatalf("role upgrade with new proxy cred must bypass debounce AND stagger immediately (A:%v==%v B:%v==%v)", hA3, hA2, hB3, hB2)
	}

	// Urgent revocation (disable Bob): MUST release at +0s for BOTH node A AND node B!
	disBody, _ := json.Marshal(map[string]any{"status": "disabled"})
	reqDis := httptest.NewRequest(http.MethodPut, "/api/members/"+created.Member.ID, bytes.NewReader(disBody))
	reqDis.Header.Set("Authorization", "Bearer "+adminTok)
	reqDis.Header.Set("Content-Type", "application/json")
	recDis := httptest.NewRecorder()
	handler.ServeHTTP(recDis, reqDis)
	if recDis.Code != http.StatusOK {
		t.Fatalf("disable failed: %d", recDis.Code)
	}

	// Zero time elapsed: BOTH nodes immediately see the new hash!
	hA4 := postAgentReport(t, handler, nodeATok, AgentReportPayload{Uptime: 44})["proxySyncHash"].(string)
	hB4 := postAgentReport(t, handler, nodeBTok, AgentReportPayload{Uptime: 44})["proxySyncHash"].(string)
	if hA4 == hA3 || hB4 == hB3 {
		t.Fatalf("urgent revocation must bypass debounce AND stagger immediately (A:%v==%v B:%v==%v)", hA4, hA3, hB4, hB3)
	}
}

func TestProxySyncDuplicatePasswordGuard(t *testing.T) {
	srv, handler, adminTok := newTestServerWithMocks(t, nil, nil)
	nodeID, _ := createTestNode(t, handler, adminTok, "dmit")
	configureNodeProxySync(t, handler, adminTok, nodeID, ProxySyncConfigDto{
		Enabled: true, ServiceName: "sing-box@anytls", SingBoxBin: "/usr/bin/sing-box",
		ConfigPath: "/etc/sing-box/anytls.json", InboundTag: "anytls-443",
	})
	now := time.Now().UnixMilli()
	_, err := srv.store.db.Exec(
		`INSERT INTO members (id, kind, name, status, role_id, sub_token, proxy_user, proxy_pass_std, created_at, updated_at)
		 VALUES ('m1','human','A','active','member_basic','tok1111111111111111','u_11111111','dup-pass',?,?),
		        ('m2','human','B','active','member_basic','tok2222222222222222','u_22222222','dup-pass',?,?)`,
		now, now, now, now,
	)
	if err != nil {
		t.Fatalf("seed dup members: %v", err)
	}
	node, _ := srv.store.GetNodeByID(nodeID)
	if _, err := srv.proxySync.BuildNodeProxyUsers(node); err == nil {
		t.Fatalf("expected duplicate password error, got nil")
	}

	// Also verify EnsureAllMembersProxyCreds backfills empty credentials safely
	_, _ = srv.store.db.Exec(`DELETE FROM members`)
	_, err = srv.store.db.Exec(
		`INSERT INTO members (id, kind, name, status, role_id, sub_token, created_at, updated_at)
		 VALUES ('m3','human','C','active','admin_full','tok3333333333333333',?,?)`,
		now, now,
	)
	if err != nil {
		t.Fatalf("seed empty-cred member: %v", err)
	}
	n, err := srv.proxySync.EnsureAllMembersProxyCreds(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("backfill expected 1 changed, got n=%d err=%v", n, err)
	}
	m3, _ := srv.store.GetMemberByID("m3")
	if m3.proxyUser == "" || m3.proxyPassStd == "" || m3.proxyPassRes == "" {
		t.Fatalf("expected backfilled std+res creds for admin_full: %+v", m3)
	}
}
