package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func newTestServerWithMocks(t *testing.T, larkSrv, workerSrv *httptest.Server) (*Server, http.Handler, string) {
	t.Helper()
	store := newTestStore(t)
	auth := NewAuthManager("test-admin-pass", "test-admin-jwt-secret")
	auth.LoadFromStore(store)
	hub := NewWSHub(store, auth)
	alerts := NewAlertEngine(store)

	var larkCfg *LarkConfig
	if larkSrv != nil {
		larkCfg = &LarkConfig{
			AppID:               "cli_test_app",
			AppSecret:           "sec_test_app",
			TenantKey:           "tenant_company_001",
			PublicOrigin:        "https://prism.example.com",
			AllowedEmailDomains: []string{"company.com"},
			BaseURL:             larkSrv.URL,
			AuthURL:             larkSrv.URL,
			HTTPClient:          larkSrv.Client(),
		}
	}
	var subSync *SubSyncClient
	if workerSrv != nil {
		subSync = NewSubSyncClient(SubSyncConfig{
			WorkerURL: workerSrv.URL,
			SyncToken: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		}, store)
		subSync.httpClient = workerSrv.Client()
	}

	srv := &Server{
		store:     store,
		auth:      auth,
		hub:       hub,
		alerts:    alerts,
		lark:      larkCfg,
		subSync:   subSync,
		proxySync: NewProxySyncCoordinator(store, subSync),
		webFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte("<html><body>prism</body></html>")},
		},
	}
	adminTok, _ := auth.SignToken(time.Hour)
	return srv, srv.routes(), adminTok
}

func TestTokenIsolationAndClientIPAntiSpoof(t *testing.T) {
	store := newTestStore(t)
	auth := NewAuthManager("admin-pass", "admin-secret")
	auth.LoadFromStore(store)

	adminTok, _ := auth.SignToken(time.Hour)
	memberTok, _ := auth.SignMemberToken("mem-abc123", 1, time.Hour)

	if _, ok := auth.VerifyMemberToken(adminTok); ok {
		t.Fatal("admin token must NEVER verify as member token")
	}
	if auth.VerifyToken(memberTok) {
		t.Fatal("member token must NEVER verify as admin token")
	}

	// Rotating admin password rotates admin secret, NOT member secret.
	if _, _, err := auth.ChangePassword(store, "new-admin-pass-2026"); err != nil {
		t.Fatalf("change password: %v", err)
	}
	if auth.VerifyToken(adminTok) {
		t.Fatal("old admin token should be invalid after password change")
	}
	if payload, ok := auth.VerifyMemberToken(memberTok); !ok || payload.Mid != "mem-abc123" {
		t.Fatal("member token should remain valid across admin password rotation")
	}

	// Non-loopback peer cannot spoof CF-Connecting-IP or X-Forwarded-For.
	reqDirect := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	reqDirect.RemoteAddr = "198.51.100.7:43210"
	reqDirect.Header.Set("CF-Connecting-IP", "1.1.1.1")
	reqDirect.Header.Set("X-Forwarded-For", "2.2.2.2, 3.3.3.3")
	if got := ClientIPFromRequest(reqDirect); got != "198.51.100.7" {
		t.Fatalf("expected direct peer IP 198.51.100.7, got %q", got)
	}

	// Local Caddy proxy (loopback) uses rightmost XFF hop appended by Caddy.
	reqProxy := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	reqProxy.RemoteAddr = "127.0.0.1:51234"
	reqProxy.Header.Set("CF-Connecting-IP", "1.1.1.1")
	reqProxy.Header.Set("X-Forwarded-For", "9.9.9.9, 203.0.113.42")
	if got := ClientIPFromRequest(reqProxy); got != "203.0.113.42" {
		t.Fatalf("expected rightmost loopback XFF hop 203.0.113.42, got %q", got)
	}
}

func TestLarkConfigRequiresAllFields(t *testing.T) {
	cfg := &LarkConfig{
		AppID:        "cli_123",
		AppSecret:    "sec_123",
		TenantKey:    "", // empty must disable Lark!
		PublicOrigin: "https://prism.example.com",
	}
	if cfg.Enabled() {
		t.Fatal("LarkConfig must NOT be enabled when TenantKey is empty")
	}
	if missing := cfg.MissingFields(); len(missing) != 1 || missing[0] != "LARK_TENANT_KEY" {
		t.Fatalf("unexpected missing fields: %v", missing)
	}
}

func TestLarkOAuthFlowTenantLockClaimAndAntiHijack(t *testing.T) {
	var (
		mu              sync.Mutex
		mockUser        map[string]any
		lastTokenBody   map[string]string
		syncedProfiles  []map[string]any
		syncCallCounter int
	)

	larkSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/authen/v2/oauth/token":
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			mu.Lock()
			lastTokenBody = b
			mu.Unlock()
			// Flat top-level JSON per Lark OAuth v2 spec (no data wrapper!)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"access_token":"u-access-tok-1","expires_in":7200}`))
		case "/open-apis/authen/v1/user_info":
			if r.Header.Get("Authorization") != "Bearer u-access-tok-1" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			mu.Lock()
			u := mockUser
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": u})
		default:
			http.NotFound(w, r)
		}
	}))
	defer larkSrv.Close()

	workerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/internal/roles" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"managed": true,
				"roles": []map[string]any{
					{"id": "admin_full", "name": "管理员全量", "description": "全量", "mode": "whitelist", "hasRestricted": true},
					{"id": "member_ai", "name": "AI 套餐", "description": "含家宽", "mode": "whitelist", "hasRestricted": true},
					{"id": "member_basic", "name": "基础套餐", "description": "普通节点", "mode": "whitelist", "hasRestricted": false},
					{"id": "router", "name": "软路由", "description": "办公室", "mode": "whitelist", "hasRestricted": false},
				},
			})
		case r.URL.Path == "/api/internal/profiles" && r.Method == http.MethodPut:
			var body struct {
				Profiles []map[string]any `json:"profiles"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			syncedProfiles = body.Profiles
			syncCallCounter++
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "count": len(body.Profiles), "hash": "hash123"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer workerSrv.Close()

	srv, handler, adminTok := newTestServerWithMocks(t, larkSrv, workerSrv)

	// Seed pre-imported rows:
	// 1. Legacy human member (alice@company.com, role=member_ai)
	// 2. Device router (kind=device, email=NULL, role=router)
	// 3. Protected admin_full row (boss@company.com, role=admin_full)
	now := time.Now().UnixMilli()
	_, err := srv.store.db.Exec(
		`INSERT INTO members (id, kind, name, email, status, role_id, sub_token, session_version, legacy_profile_id, created_at, updated_at)
		 VALUES
		 ('mem-alice', 'human', 'Alice Old', 'alice@company.com', 'active', 'member_ai', 'LegacyAliceToken1234567890', 1, 'old-alice', ?, ?),
		 ('mem-router', 'device', '办公室软路由', NULL, 'active', 'router', 'RouterDeviceToken123456789', 1, 'old-router', ?, ?),
		 ('mem-boss', 'human', 'Boss', 'boss@company.com', 'active', 'admin_full', 'BossAdminFullToken12345678', 1, 'old-boss', ?, ?)`,
		now, now, now, now, now, now,
	)
	if err != nil {
		t.Fatalf("seed members: %v", err)
	}

	runLarkLogin := func(user map[string]any) *httptest.ResponseRecorder {
		mu.Lock()
		mockUser = user
		mu.Unlock()

		// Step 1: GET /api/auth/lark/login
		rec1 := httptest.NewRecorder()
		req1 := httptest.NewRequest(http.MethodGet, "https://prism.example.com/api/auth/lark/login", nil)
		handler.ServeHTTP(rec1, req1)
		if rec1.Code != http.StatusFound {
			t.Fatalf("expected 302 from lark login, got %d", rec1.Code)
		}
		loc, err := url.Parse(rec1.Header().Get("Location"))
		if err != nil {
			t.Fatalf("parse authorize location: %v", err)
		}
		if loc.Query().Get("scope") != "contact:user.email:readonly" {
			t.Fatalf("missing email scope: %s", loc.RawQuery)
		}
		if loc.Query().Get("code_challenge_method") != "S256" || loc.Query().Get("code_challenge") == "" {
			t.Fatalf("missing PKCE challenge: %s", loc.RawQuery)
		}
		if loc.Query().Get("redirect_uri") != "https://prism.example.com/api/auth/lark/callback" {
			t.Fatalf("unexpected redirect_uri: %s", loc.Query().Get("redirect_uri"))
		}
		state := loc.Query().Get("state")

		// Step 2: GET /api/auth/lark/callback with state cookie
		rec2 := httptest.NewRecorder()
		req2 := httptest.NewRequest(http.MethodGet, "https://prism.example.com/api/auth/lark/callback?code=authcode_1&state="+url.QueryEscape(state), nil)
		for _, c := range rec1.Result().Cookies() {
			req2.AddCookie(c)
		}
		handler.ServeHTTP(rec2, req2)
		return rec2
	}

	// Case A: External tenant rejected
	recExt := runLarkLogin(map[string]any{
		"open_id":    "ou_evil",
		"tenant_key": "tenant_other_999",
		"name":       "Outsider",
		"email":      "alice@company.com",
	})
	if got := recExt.Header().Get("Location"); got != "/me?error=tenant_mismatch" {
		t.Fatalf("expected tenant_mismatch redirect, got %q", got)
	}
	// Verify v2 token request sent redirect_uri and code_verifier
	mu.Lock()
	if lastTokenBody["redirect_uri"] != "https://prism.example.com/api/auth/lark/callback" || lastTokenBody["code_verifier"] == "" {
		t.Fatalf("expected redirect_uri and code_verifier in Lark v2 token exchange, got %+v", lastTokenBody)
	}
	mu.Unlock()

	// Case B: Alice claims her legacy profile keeping her exact sub_token & member_ai role
	recAlice := runLarkLogin(map[string]any{
		"open_id":          "ou_alice",
		"union_id":         "on_alice",
		"tenant_key":       "tenant_company_001",
		"name":             "Alice",
		"enterprise_email": "ALICE@company.com",
	})
	if got := recAlice.Header().Get("Location"); got != "/me" {
		t.Fatalf("expected /me redirect for Alice, got %q", got)
	}
	aliceRow, _ := srv.store.GetMemberByID("mem-alice")
	if aliceRow == nil || aliceRow.larkOpenID != "ou_alice" || aliceRow.subToken != "LegacyAliceToken1234567890" || aliceRow.roleID != "member_ai" {
		t.Fatalf("Alice legacy claim mismatch: %+v", aliceRow)
	}

	// Extract Alice's session cookie and verify GET /api/me
	var aliceCookie *http.Cookie
	for _, c := range recAlice.Result().Cookies() {
		if c.Name == memberSessionCookie {
			aliceCookie = c
		}
	}
	if aliceCookie == nil {
		t.Fatal("expected prism_member_sess cookie for Alice")
	}
	recMe := httptest.NewRecorder()
	reqMe := httptest.NewRequest(http.MethodGet, "https://prism.example.com/api/me", nil)
	reqMe.AddCookie(aliceCookie)
	handler.ServeHTTP(recMe, reqMe)
	var meResp MeResponse
	_ = json.NewDecoder(recMe.Body).Decode(&meResp)
	if !meResp.Authenticated || meResp.Member == nil || meResp.Member.SubToken != "LegacyAliceToken1234567890" {
		t.Fatalf("unexpected /api/me response: %+v", meResp)
	}

	// Case C: Phone-only user (empty email) MUST NOT hijack mem-router (device with NULL email); auto-provisions new member_basic
	recPhone := runLarkLogin(map[string]any{
		"open_id":    "ou_phone_only",
		"tenant_key": "tenant_company_001",
		"name":       "Phone User",
		"email":      "",
	})
	if got := recPhone.Header().Get("Location"); got != "/me" {
		t.Fatalf("expected /me redirect for phone-only user, got %q", got)
	}
	routerRow, _ := srv.store.GetMemberByID("mem-router")
	if routerRow.larkOpenID != "" {
		t.Fatalf("SECURITY BUG: phone-only user hijacked device router! lark_open_id=%q", routerRow.larkOpenID)
	}

	// Case D: Boss with role=admin_full MUST NOT be auto-claimed by email match
	recBoss := runLarkLogin(map[string]any{
		"open_id":    "ou_boss_claim",
		"tenant_key": "tenant_company_001",
		"name":       "Boss Impostor",
		"email":      "boss@company.com",
	})
	if got := recBoss.Header().Get("Location"); got != "/me?error=not_provisioned" {
		t.Fatalf("expected admin_full email auto-claim blocked (/me?error=not_provisioned), got %q", got)
	}
	bossRow, _ := srv.store.GetMemberByID("mem-boss")
	if bossRow.larkOpenID != "" {
		t.Fatalf("SECURITY BUG: admin_full account was auto-claimed!")
	}

	// Case E: CSRF checks on POST /api/me/rotate-token
	// E1: reject same-site (sibling subdomain)
	reqCSRF1 := httptest.NewRequest(http.MethodPost, "https://prism.example.com/api/me/rotate-token", strings.NewReader(`{}`))
	reqCSRF1.Header.Set("Content-Type", "application/json")
	reqCSRF1.Header.Set("Sec-Fetch-Site", "same-site")
	reqCSRF1.AddCookie(aliceCookie)
	recCSRF1 := httptest.NewRecorder()
	handler.ServeHTTP(recCSRF1, reqCSRF1)
	if recCSRF1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site: same-site, got %d", recCSRF1.Code)
	}

	// E2: reject wrong Origin
	reqCSRF2 := httptest.NewRequest(http.MethodPost, "https://prism.example.com/api/me/rotate-token", strings.NewReader(`{}`))
	reqCSRF2.Header.Set("Content-Type", "application/json")
	reqCSRF2.Header.Set("Origin", "https://sub.example.com")
	reqCSRF2.AddCookie(aliceCookie)
	recCSRF2 := httptest.NewRecorder()
	handler.ServeHTTP(recCSRF2, reqCSRF2)
	if recCSRF2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", recCSRF2.Code)
	}

	// E3: valid same-origin rotate works 3 times, 4th returns 429
	for i := 1; i <= 4; i++ {
		reqRot := httptest.NewRequest(http.MethodPost, "https://prism.example.com/api/me/rotate-token", strings.NewReader(`{}`))
		reqRot.Header.Set("Content-Type", "application/json")
		reqRot.Header.Set("Origin", "https://prism.example.com")
		reqRot.Header.Set("Sec-Fetch-Site", "same-origin")
		reqRot.AddCookie(aliceCookie)
		recRot := httptest.NewRecorder()
		handler.ServeHTTP(recRot, reqRot)
		if i <= 3 && recRot.Code != http.StatusOK {
			t.Fatalf("rotate attempt %d expected 200, got %d: %s", i, recRot.Code, recRot.Body.String())
		}
		if i == 4 && recRot.Code != http.StatusTooManyRequests {
			t.Fatalf("rotate attempt 4 expected 429, got %d", recRot.Code)
		}
	}

	// Case F: Admin disables Alice -> session_version bumps -> existing cookie immediately invalid on /api/me
	reqDis := httptest.NewRequest(http.MethodPut, "https://prism.example.com/api/members/mem-alice", strings.NewReader(`{"status":"disabled"}`))
	reqDis.Header.Set("Authorization", "Bearer "+adminTok)
	reqDis.Header.Set("Content-Type", "application/json")
	recDis := httptest.NewRecorder()
	handler.ServeHTTP(recDis, reqDis)
	if recDis.Code != http.StatusOK {
		t.Fatalf("admin disable alice expected 200, got %d: %s", recDis.Code, recDis.Body.String())
	}

	recMeAfter := httptest.NewRecorder()
	reqMeAfter := httptest.NewRequest(http.MethodGet, "https://prism.example.com/api/me", nil)
	reqMeAfter.AddCookie(aliceCookie)
	handler.ServeHTTP(recMeAfter, reqMeAfter)
	var meAfter MeResponse
	_ = json.NewDecoder(recMeAfter.Body).Decode(&meAfter)
	if meAfter.Authenticated {
		t.Fatal("disabled member cookie must be revoked immediately via session_version check")
	}

	// Re-login via Lark for disabled Alice -> /me?error=disabled
	recAliceDis := runLarkLogin(map[string]any{
		"open_id":          "ou_alice",
		"tenant_key":       "tenant_company_001",
		"name":             "Alice",
		"enterprise_email": "alice@company.com",
	})
	if got := recAliceDis.Header().Get("Location"); got != "/me?error=disabled" {
		t.Fatalf("expected /me?error=disabled for disabled member, got %q", got)
	}

	mu.Lock()
	if syncCallCounter == 0 || len(syncedProfiles) == 0 {
		t.Fatalf("expected worker sync to be invoked, calls=%d profiles=%d", syncCallCounter, len(syncedProfiles))
	}
	mu.Unlock()
}

func TestLegacyImportCompletenessAndEmbedSSOTicket(t *testing.T) {
	var (
		mu              sync.Mutex
		lastMigrateHits map[string]string
		lastSyncedCount int
	)

	workerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/internal/roles" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"managed": false,
				"roles": []map[string]any{
					{"id": "member_ai", "name": "AI 套餐", "mode": "whitelist", "hasRestricted": true},
					{"id": "router", "name": "软路由", "mode": "whitelist", "hasRestricted": false},
				},
			})
		case r.URL.Path == "/api/internal/profiles" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"managed": false,
				"profiles": []map[string]any{
					{"id": "p1", "name": "张三", "token": "TokenZhangSan1234567890", "enabled": true, "mode": "whitelist", "policies": "inherit"},
					{"id": "p2", "name": "办公室软路由", "token": "TokenOfficeRouter123456", "enabled": false, "mode": "blacklist", "policies": []any{map[string]any{"id": "x"}}},
				},
			})
		case r.URL.Path == "/api/internal/profiles" && r.Method == http.MethodPut:
			var body struct {
				Profiles    []map[string]any  `json:"profiles"`
				MigrateHits map[string]string `json:"migrateHits"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastMigrateHits = body.MigrateHits
			lastSyncedCount = len(body.Profiles)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "count": len(body.Profiles), "hash": "importhash", "migratedHits": len(body.MigrateHits)})
		default:
			http.NotFound(w, r)
		}
	}))
	defer workerSrv.Close()

	srv, handler, adminTok := newTestServerWithMocks(t, nil, workerSrv)

	// 1. Legacy preview detects custom policies & disabled state
	reqPrev := httptest.NewRequest(http.MethodGet, "/api/members/legacy-preview", nil)
	reqPrev.Header.Set("Authorization", "Bearer "+adminTok)
	recPrev := httptest.NewRecorder()
	handler.ServeHTTP(recPrev, reqPrev)
	if recPrev.Code != http.StatusOK {
		t.Fatalf("legacy-preview expected 200, got %d: %s", recPrev.Code, recPrev.Body.String())
	}
	var prevResp struct {
		Profiles []LegacyProfileDto `json:"profiles"`
	}
	_ = json.NewDecoder(recPrev.Body).Decode(&prevResp)
	if len(prevResp.Profiles) != 2 || prevResp.Profiles[1].Enabled != false || !prevResp.Profiles[1].HasCustomPols {
		t.Fatalf("unexpected legacy preview: %+v", prevResp.Profiles)
	}

	// 2. Partial import (only 1 of 2 profiles) MUST be rejected with 400
	partialBody := `{"items":[{"legacyId":"p1","name":"张三","kind":"human","email":"zs@company.com","roleId":"member_ai","status":"active"}]}`
	reqPartial := httptest.NewRequest(http.MethodPost, "/api/members/import-legacy", strings.NewReader(partialBody))
	reqPartial.Header.Set("Authorization", "Bearer "+adminTok)
	reqPartial.Header.Set("Content-Type", "application/json")
	recPartial := httptest.NewRecorder()
	handler.ServeHTTP(recPartial, reqPartial)
	if recPartial.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for partial legacy import, got %d: %s", recPartial.Code, recPartial.Body.String())
	}

	// 3. Complete import succeeds, preserves tokens/disabled status, and passes migrateHits
	fullBody := `{"items":[
		{"legacyId":"p1","name":"张三","kind":"human","email":"zs@company.com","roleId":"member_ai","status":"active"},
		{"legacyId":"p2","name":"办公室软路由","kind":"device","email":"","roleId":"router","status":"disabled"}
	]}`
	reqFull := httptest.NewRequest(http.MethodPost, "/api/members/import-legacy", strings.NewReader(fullBody))
	reqFull.Header.Set("Authorization", "Bearer "+adminTok)
	reqFull.Header.Set("Content-Type", "application/json")
	recFull := httptest.NewRecorder()
	handler.ServeHTTP(recFull, reqFull)
	if recFull.Code != http.StatusOK {
		t.Fatalf("expected 200 for full legacy import, got %d: %s", recFull.Code, recFull.Body.String())
	}
	mu.Lock()
	if lastSyncedCount != 2 || lastMigrateHits["p1"] == "" || lastMigrateHits["p2"] == "" {
		t.Fatalf("expected migrateHits for both legacy profiles, got count=%d mig=%+v", lastSyncedCount, lastMigrateHits)
	}
	mu.Unlock()

	// 4. Embed SSO ticket matches cf-sub-worker HMAC-SHA256 base64url contract byte-for-byte
	reqSSO := httptest.NewRequest(http.MethodPost, "/api/sub/embed-session", bytes.NewReader([]byte(`{}`)))
	reqSSO.Header.Set("Authorization", "Bearer "+adminTok)
	recSSO := httptest.NewRecorder()
	handler.ServeHTTP(recSSO, reqSSO)
	if recSSO.Code != http.StatusOK {
		t.Fatalf("embed-session expected 200, got %d", recSSO.Code)
	}
	var ssoResp EmbedSessionResponse
	_ = json.NewDecoder(recSSO.Body).Decode(&ssoResp)
	u, err := url.Parse(ssoResp.URL)
	if err != nil || u.Path != "/admin/sso" {
		t.Fatalf("unexpected embed URL: %q", ssoResp.URL)
	}
	parts := strings.Split(u.Query().Get("ticket"), ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3-part ticket, got %q", u.Query().Get("ticket"))
	}
	mac := hmac.New(sha256.New, []byte(srv.subSync.cfg.SyncToken))
	mac.Write([]byte("sso:" + parts[0] + ":" + parts[1]))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if parts[2] != expectedSig {
		t.Fatalf("SSO HMAC mismatch: got %q want %q", parts[2], expectedSig)
	}

	// 5. HTML responses carry security headers
	reqHTML := httptest.NewRequest(http.MethodGet, "/me", nil)
	recHTML := httptest.NewRecorder()
	handler.ServeHTTP(recHTML, reqHTML)
	if recHTML.Header().Get("X-Frame-Options") != "DENY" || recHTML.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing HTML security headers: XFO=%q RP=%q", recHTML.Header().Get("X-Frame-Options"), recHTML.Header().Get("Referrer-Policy"))
	}

	// 6. Async sync worker handles background retry without deadlocking SQLite
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.subSync.Start(ctx)
	if err := srv.subSync.TriggerAndWait(ctx, time.Second); err != nil {
		t.Fatalf("background sync failed: %v", err)
	}
	if srv.store.GetSetting("sub_sync_dirty") != "0" {
		t.Fatalf("expected sub_sync_dirty=0 after sync")
	}

	// 7. Masked bootstrap hides price/dates
	_, _ = srv.store.db.Exec(
		`INSERT INTO nodes (id, name, token_hash, price, purchase_date, expire_date, created_at) VALUES ('n1','HK','hash1',99.5,'2026-01-01','2027-01-01',?)`,
		time.Now().UnixMilli(),
	)
	_ = srv.store.UpdateSettings(map[string]string{"public_access": "masked"})
	boot, err := srv.store.BuildBootstrap(false)
	if err != nil {
		t.Fatalf("build masked bootstrap: %v", err)
	}
	if len(boot.Nodes) != 1 || boot.Nodes[0].Price != 0 || boot.Nodes[0].ExpireDate != "" || boot.Nodes[0].PurchaseDate != "" {
		t.Fatalf("expected masked node to redact price/dates, got %+v", boot.Nodes[0])
	}

	// Suppress unused import lint if io needed later
	_ = io.Discard
}
