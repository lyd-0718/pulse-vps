package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStripJSONC(t *testing.T) {
	input := `{
  // top-level comment
  "url": "https://example.com//keep-me/*not-comment*/",
  /* multi-line
     comment */
  "arr": [
    "a",
    "b", // trailing comma below
  ],
}
`
	cleaned := stripJSONC([]byte(input))
	var parsed map[string]any
	if err := json.Unmarshal(cleaned, &parsed); err != nil {
		t.Fatalf("stripJSONC output invalid JSON: %v\n%s", err, string(cleaned))
	}
	if parsed["url"] != "https://example.com//keep-me/*not-comment*/" {
		t.Fatalf("corrupted string literal: %v", parsed["url"])
	}
}

func sampleDmitConfig() []byte {
	return []byte(`{
  // dmit anytls config
  "inbounds": [
    {
      "type": "anytls",
      "tag": "anytls-443",
      "listen": "::",
      "listen_port": 443,
      "users": [
        {"name": "dmit", "password": "legacy-dmit-pw"},
        {"name": "isp", "password": "static-isp-pw"},
        {"name": "exit47", "password": "legacy-exit47-pw"},
        {"name": "exit103", "password": "static-103-pw"},
        {"name": "ws9155", "password": "static-ws-pw"}
      ]
    }
  ],
  "route": {
    "rules": [
      {
        "auth_user": ["exit47"],
        "action": "sniff"
      },
      {
        "auth_user": ["isp"],
        "outbound": "socks-isp"
      },
      {
        "auth_user": ["exit47"],
        "domain_suffix": ["openai.com", "claude.ai"],
        "outbound": "socks-us-res"
      }
    ]
  }
}`)
}

func extractUsersAndRoutes(t *testing.T, raw []byte) (map[string]string, [][]string) {
	t.Helper()
	var doc struct {
		Inbounds []struct {
			Tag   string `json:"tag"`
			Users []struct {
				Name     string `json:"name"`
				Password string `json:"password"`
			} `json:"users"`
		} `json:"inbounds"`
		Route struct {
			Rules []struct {
				Action   string   `json:"action"`
				Outbound string   `json:"outbound"`
				AuthUser []string `json:"auth_user"`
			} `json:"rules"`
		} `json:"route"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode patched config: %v", err)
	}
	users := map[string]string{}
	for _, u := range doc.Inbounds[0].Users {
		users[u.Name] = u.Password
	}
	rules := make([][]string, 0, len(doc.Route.Rules))
	for _, r := range doc.Route.Rules {
		rules = append(rules, r.AuthUser)
	}
	return users, rules
}

func TestApplyProxyUsers_DmitDualRulesAndLegacyRoundTrip(t *testing.T) {
	dir := t.TempDir()
	sidecar := filepath.Join(dir, "anytls.json.prism.legacy.bak")

	resp := AgentProxyUsersResponse{
		InboundTag:       "anytls-443",
		ManageRes:        true,
		ResOutboundTag:   "socks-us-res",
		ResSniffAuthRule: true,
		KeepLegacy:       true,
		LegacyStdUsers:   []string{"dmit"},
		LegacyResUsers:   []string{"exit47"},
		StdUsers: []ProxyUserEntry{
			{Name: "u_11111111", Password: "pw-u1-std"},
			{Name: "u_22222222", Password: "pw-u2-std"},
		},
		ResUsers: []ProxyUserEntry{
			{Name: "u_11111111_res", Password: "pw-u1-res"},
		},
	}

	out1, counts1, err := ApplyProxyUsersToJSON(sampleDmitConfig(), resp, sidecar)
	if err != nil {
		t.Fatalf("apply keepLegacy=true failed: %v", err)
	}
	if counts1.StaticCount != 3 || counts1.LegacyCount != 2 || counts1.StdCount != 2 || counts1.ResCount != 1 {
		t.Fatalf("unexpected counts1: %+v", counts1)
	}

	users1, rules1 := extractUsersAndRoutes(t, out1)
	for _, mustKeep := range []string{"isp", "exit103", "ws9155", "dmit", "exit47", "u_11111111", "u_22222222", "u_11111111_res"} {
		if users1[mustKeep] == "" {
			t.Fatalf("missing user %q in patched dmit config", mustKeep)
		}
	}
	wantResAuth := []string{"exit47", "u_11111111_res"}
	if !reflect.DeepEqual(rules1[0], wantResAuth) || !reflect.DeepEqual(rules1[2], wantResAuth) {
		t.Fatalf("dmit BOTH sniff & outbound rules must match %v, got sniff=%v outbound=%v", wantResAuth, rules1[0], rules1[2])
	}
	if !reflect.DeepEqual(rules1[1], []string{"isp"}) {
		t.Fatalf("static isp route rule must stay untouched, got %v", rules1[1])
	}

	// Verify sidecar file created with 0600 permissions
	info, err := os.Stat(sidecar)
	if err != nil {
		t.Fatalf("sidecar not created: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("sidecar must be 0600, got %o", info.Mode().Perm())
	}

	// Now turn keepLegacy=false: legacy users removed, static users + managed users kept
	resp.KeepLegacy = false
	out2, counts2, err := ApplyProxyUsersToJSON(out1, resp, sidecar)
	if err != nil {
		t.Fatalf("apply keepLegacy=false failed: %v", err)
	}
	if counts2.StaticCount != 3 || counts2.LegacyCount != 0 || counts2.StdCount != 2 || counts2.ResCount != 1 {
		t.Fatalf("unexpected counts2: %+v", counts2)
	}
	users2, rules2 := extractUsersAndRoutes(t, out2)
	if _, has := users2["dmit"]; has {
		t.Fatalf("legacy dmit should have been stripped")
	}
	if _, has := users2["exit47"]; has {
		t.Fatalf("legacy exit47 should have been stripped")
	}
	if users2["isp"] != "static-isp-pw" {
		t.Fatalf("static isp must still exist")
	}
	if !reflect.DeepEqual(rules2[0], []string{"u_11111111_res"}) || !reflect.DeepEqual(rules2[2], []string{"u_11111111_res"}) {
		t.Fatalf("unexpected rules2: sniff=%v outbound=%v", rules2[0], rules2[2])
	}

	// Turn keepLegacy=true back ON: must restore dmit & exit47 losslessly from sidecar!
	resp.KeepLegacy = true
	out3, _, err := ApplyProxyUsersToJSON(out2, resp, sidecar)
	if err != nil {
		t.Fatalf("restore keepLegacy=true failed: %v", err)
	}
	users3, _ := extractUsersAndRoutes(t, out3)
	if users3["dmit"] != "legacy-dmit-pw" || users3["exit47"] != "legacy-exit47-pw" {
		t.Fatalf("sidecar restore failed: dmit=%q exit47=%q", users3["dmit"], users3["exit47"])
	}
}

func TestApplyProxyUsers_HKManageResFalse(t *testing.T) {
	hkCfg := []byte(`{
  "inbounds": [
    {
      "type": "anytls",
      "tag": "hk-anytls",
      "users": [
        {"name": "hk-user-01", "password": "legacy-hk-pw"},
        {"name": "corp-ecs", "password": "static-corp-pw"}
      ]
    }
  ],
  "route": {
    "rules": [
      {"auth_user": ["corp-ecs"], "outbound": "corp-ecs-anytls"}
    ]
  }
}`)
	resp := AgentProxyUsersResponse{
		InboundTag:     "hk-anytls",
		ManageRes:      false,
		KeepLegacy:     true,
		LegacyStdUsers: []string{"hk-user-01"},
		StdUsers:       []ProxyUserEntry{{Name: "u_abcdef01", Password: "pw-hk-u1"}},
		ResUsers:       []ProxyUserEntry{{Name: "u_abcdef01_res", Password: "should-never-appear"}},
	}
	out, counts, err := ApplyProxyUsersToJSON(hkCfg, resp, "")
	if err != nil {
		t.Fatalf("hk apply failed: %v", err)
	}
	if counts.StaticCount != 1 || counts.StdCount != 1 || counts.ResCount != 0 {
		t.Fatalf("unexpected hk counts: %+v", counts)
	}
	users, rules := extractUsersAndRoutes(t, out)
	if users["corp-ecs"] != "static-corp-pw" || users["hk-user-01"] != "legacy-hk-pw" || users["u_abcdef01"] != "pw-hk-u1" {
		t.Fatalf("unexpected hk users: %+v", users)
	}
	if _, leaked := users["u_abcdef01_res"]; leaked {
		t.Fatalf("manageRes=false node must NEVER include resUsers")
	}
	if !reflect.DeepEqual(rules[0], []string{"corp-ecs"}) {
		t.Fatalf("hk corp-ecs route must remain untouched: %v", rules[0])
	}
}

func TestApplyProxyUsers_EmptyResWritesSentinelNeverEmptyArray(t *testing.T) {
	resp := AgentProxyUsersResponse{
		InboundTag:       "anytls-443",
		ManageRes:        true,
		ResOutboundTag:   "socks-us-res",
		ResSniffAuthRule: true,
		KeepLegacy:       false,
		LegacyStdUsers:   []string{"dmit"},
		LegacyResUsers:   []string{"exit47"},
		StdUsers:         []ProxyUserEntry{{Name: "u_11111111", Password: "pw-std"}},
		ResUsers:         []ProxyUserEntry{},
	}
	out, _, err := ApplyProxyUsersToJSON(sampleDmitConfig(), resp, "")
	if err != nil {
		t.Fatalf("empty res apply failed: %v", err)
	}
	_, rules := extractUsersAndRoutes(t, out)
	want := []string{sentinelNobodyUser}
	if !reflect.DeepEqual(rules[0], want) || !reflect.DeepEqual(rules[2], want) {
		t.Fatalf("empty res auth_user MUST use sentinel %v (never []), got sniff=%v outbound=%v", want, rules[0], rules[2])
	}
}

func TestApplyProxyUsers_SafetyAborts(t *testing.T) {
	base := sampleDmitConfig()

	// 1. Wrong inbound tag (0 matches)
	if _, _, err := ApplyProxyUsersToJSON(base, AgentProxyUsersResponse{InboundTag: "missing"}, ""); err == nil {
		t.Fatal("expected error for missing inbound tag")
	}

	// 2. Duplicate password colliding with static user 'isp'
	dupResp := AgentProxyUsersResponse{
		InboundTag: "anytls-443",
		StdUsers:   []ProxyUserEntry{{Name: "u_11111111", Password: "static-isp-pw"}},
	}
	if _, _, err := ApplyProxyUsersToJSON(base, dupResp, ""); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate password error, got %v", err)
	}

	// 3. Duplicate outbound route rules (>1 matches)
	dupRoute := []byte(`{
  "inbounds": [{"type":"anytls","tag":"anytls-443","users":[{"name":"dmit","password":"pw1"}]}],
  "route": {"rules": [
    {"auth_user":["exit47"],"outbound":"socks-us-res"},
    {"auth_user":["exit47"],"outbound":"socks-us-res"}
  ]}
}`)
	if _, _, err := ApplyProxyUsersToJSON(dupRoute, AgentProxyUsersResponse{
		InboundTag:     "anytls-443",
		ManageRes:      true,
		ResOutboundTag: "socks-us-res",
		StdUsers:       []ProxyUserEntry{{Name: "u_11111111", Password: "pw2"}},
	}, ""); err == nil {
		t.Fatal("expected error when >1 route rules match resOutboundTag")
	}

	// 4. Sniff rule required but missing
	noSniff := []byte(`{
  "inbounds": [{"type":"anytls","tag":"anytls-443","users":[{"name":"dmit","password":"pw1"}]}],
  "route": {"rules": [
    {"action":"sniff"},
    {"auth_user":["exit47"],"outbound":"socks-us-res"}
  ]}
}`)
	if _, _, err := ApplyProxyUsersToJSON(noSniff, AgentProxyUsersResponse{
		InboundTag:       "anytls-443",
		ManageRes:        true,
		ResOutboundTag:   "socks-us-res",
		ResSniffAuthRule: true,
		StdUsers:         []ProxyUserEntry{{Name: "u_11111111", Password: "pw2"}},
	}, ""); err == nil {
		t.Fatal("expected error when resSniffAuthRule=true but no sniff rule has auth_user")
	}
}

func TestApplyAndReload_CheckFailRollbackAndIdempotency(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "anytls.json")
	orig := sampleDmitConfig()
	if err := os.WriteFile(cfgPath, orig, 0o640); err != nil {
		t.Fatalf("write orig: %v", err)
	}

	resp := AgentProxyUsersResponse{
		Hash:             "h1",
		ServiceName:      "sing-box@anytls",
		SingBoxBin:       "/usr/bin/sing-box",
		ConfigPath:       cfgPath,
		InboundTag:       "anytls-443",
		ManageRes:        true,
		ResOutboundTag:   "socks-us-res",
		ResSniffAuthRule: true,
		KeepLegacy:       true,
		LegacyStdUsers:   []string{"dmit"},
		LegacyResUsers:   []string{"exit47"},
		StdUsers:         []ProxyUserEntry{{Name: "u_11111111", Password: "pw-u1"}},
		ResUsers:         []ProxyUserEntry{{Name: "u_11111111_res", Password: "pw-u1-res"}},
	}

	// Case 1: sing-box check fails -> live config MUST stay untouched, systemctl NEVER called
	var cmds []string
	applier := &ProxySyncApplier{
		LivenessWait: 5 * time.Millisecond,
		RunCmd: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			cmds = append(cmds, name+" "+strings.Join(args, " "))
			if strings.HasSuffix(name, "sing-box") {
				return []byte("invalid config syntax"), errors.New("exit 1")
			}
			return []byte("ok"), nil
		},
	}
	if _, _, err := applier.ApplyAndReload(context.Background(), resp); err == nil {
		t.Fatal("expected error when sing-box check fails")
	}
	if len(cmds) != 1 {
		t.Fatalf("systemctl must not be called after check failure, got cmds=%v", cmds)
	}
	afterFail, _ := os.ReadFile(cfgPath)
	if string(afterFail) != string(orig) {
		t.Fatal("live config was mutated despite sing-box check failure")
	}
	if _, err := os.Stat(cfgPath + ".prism.tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file should have been cleaned up on check failure")
	}

	// Case 2: sing-box check passes, reload passes, but is-active reports failed -> MUST rollback + restart!
	cmds = nil
	applier.RunCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		cmds = append(cmds, name+" "+strings.Join(args, " "))
		if name == "systemctl" && len(args) >= 1 && args[0] == "is-active" {
			return []byte("failed"), errors.New("exit 3")
		}
		return []byte("ok"), nil
	}
	if _, _, err := applier.ApplyAndReload(context.Background(), resp); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("expected rollback error, got %v", err)
	}
	afterRollback, _ := os.ReadFile(cfgPath)
	if string(afterRollback) != string(orig) {
		t.Fatal("config was NOT rolled back to original bytes after failed liveness check")
	}
	if len(cmds) != 4 || !strings.Contains(cmds[1], "systemctl restart sing-box@anytls") || !strings.Contains(cmds[3], "systemctl restart sing-box@anytls") {
		t.Fatalf("expected check -> restart -> is-active -> restart rollback, got %v", cmds)
	}

	// Case 3: Full success -> applies config, preserves 0640 mode, and second call is a byte-for-byte no-op!
	cmds = nil
	applier.RunCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		cmds = append(cmds, name+" "+strings.Join(args, " "))
		if name == "systemctl" && len(args) >= 1 && args[0] == "is-active" {
			return []byte("active\n"), nil
		}
		return []byte("ok"), nil
	}
	counts, reloaded, err := applier.ApplyAndReload(context.Background(), resp)
	if err != nil || !reloaded {
		t.Fatalf("expected clean reload, got reloaded=%v err=%v", reloaded, err)
	}
	if counts.StdCount != 1 || counts.ResCount != 1 || counts.StaticCount != 3 {
		t.Fatalf("unexpected counts: %+v", counts)
	}
	info, _ := os.Stat(cfgPath)
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("file mode 0640 not preserved, got %o", info.Mode().Perm())
	}
	if _, err := os.Stat(cfgPath + ".prism.orig.bak"); err != nil {
		t.Fatalf("expected .prism.orig.bak to exist: %v", err)
	}
	// Ensure NO stray *.json sidecar files were created next to cfgPath (breaks sing-box -C <dir>!)
	matches, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(matches) != 1 || matches[0] != cfgPath {
		t.Fatalf("expected ONLY %s to match *.json in config dir, got %v", cfgPath, matches)
	}

	// Second call with identical desired users -> idempotent no-op (ZERO commands run!)
	cmds = nil
	_, reloaded2, err := applier.ApplyAndReload(context.Background(), resp)
	if err != nil || reloaded2 || len(cmds) != 0 {
		t.Fatalf("expected idempotent no-op on identical config, got reloaded=%v cmds=%v err=%v", reloaded2, cmds, err)
	}
}

func TestApplyProxyUsers_CleansV2RayAPIWhenStatsListenEmpty(t *testing.T) {
	// Case 1: experimental only contains v2ray_api -> entire experimental object deleted
	withOnlyV2Ray := []byte(`{
  "inbounds": [
    {"type": "anytls", "tag": "anytls-443", "users": [{"name": "u_11111111", "password": "pw1"}]}
  ],
  "experimental": {
    "v2ray_api": {
      "listen": "127.0.0.1:10085",
      "stats": {"enabled": true, "users": ["u_11111111"]}
    }
  }
}`)
	resp := AgentProxyUsersResponse{
		InboundTag:  "anytls-443",
		StatsListen: "",
		StdUsers:    []ProxyUserEntry{{Name: "u_11111111", Password: "pw1"}},
	}
	out1, _, err := ApplyProxyUsersToJSON(withOnlyV2Ray, resp, "")
	if err != nil {
		t.Fatalf("clean v2ray_api failed: %v", err)
	}
	var doc1 map[string]any
	if err := json.Unmarshal(out1, &doc1); err != nil {
		t.Fatalf("decode out1: %v", err)
	}
	if _, hasExp := doc1["experimental"]; hasExp {
		t.Fatalf("expected empty experimental object to be deleted, got: %s", string(out1))
	}

	// Case 2: experimental has clash_api + v2ray_api -> only v2ray_api removed, clash_api preserved
	withOtherExp := []byte(`{
  "inbounds": [
    {"type": "anytls", "tag": "anytls-443", "users": [{"name": "u_11111111", "password": "pw1"}]}
  ],
  "experimental": {
    "clash_api": {"external_controller": "127.0.0.1:9090"},
    "v2ray_api": {"listen": "127.0.0.1:10085"}
  }
}`)
	out2, _, err := ApplyProxyUsersToJSON(withOtherExp, resp, "")
	if err != nil {
		t.Fatalf("clean v2ray_api preserving clash_api failed: %v", err)
	}
	var doc2 map[string]any
	if err := json.Unmarshal(out2, &doc2); err != nil {
		t.Fatalf("decode out2: %v", err)
	}
	exp, ok := doc2["experimental"].(map[string]any)
	if !ok {
		t.Fatalf("expected experimental to remain when clash_api is present: %s", string(out2))
	}
	if _, hasV2Ray := exp["v2ray_api"]; hasV2Ray {
		t.Fatalf("expected v2ray_api to be deleted: %s", string(out2))
	}
	if _, hasClash := exp["clash_api"]; !hasClash {
		t.Fatalf("expected clash_api to be preserved: %s", string(out2))
	}
}

func TestApplyProxyUsers_EmptyUsersInjectsIdempotentSentinel(t *testing.T) {
	noStaticCfg := []byte(`{
  "inbounds": [
    {
      "type": "anytls",
      "tag": "anytls-443",
      "users": [
        {"name": "u_11111111", "password": "pw-u1"}
      ]
    }
  ]
}`)
	// All active members exceeded/disabled under KeepLegacy=false -> inject sentinelNobodyUser
	emptyResp := AgentProxyUsersResponse{
		InboundTag:  "anytls-443",
		KeepLegacy:  false,
		StatsListen: "127.0.0.1:10085",
		StdUsers:    []ProxyUserEntry{},
	}
	out1, counts1, err := ApplyProxyUsersToJSON(noStaticCfg, emptyResp, "")
	if err != nil {
		t.Fatalf("expected sentinel injection instead of refusing empty list: %v", err)
	}
	if counts1.StdCount != 0 || counts1.StaticCount != 0 || counts1.LegacyCount != 0 {
		t.Fatalf("sentinel must not count as real user: %+v", counts1)
	}
	users1, _ := extractUsersAndRoutes(t, out1)
	if len(users1) != 1 || len(users1[sentinelNobodyUser]) < 32 {
		t.Fatalf("expected single sentinel user with strong CSPRNG password, got: %+v", users1)
	}

	// Second apply must reuse existing sentinel password -> byte-for-byte idempotent!
	out2, _, err := ApplyProxyUsersToJSON(out1, emptyResp, "")
	if err != nil {
		t.Fatalf("second sentinel apply failed: %v", err)
	}
	if !bytes.Equal(out1, out2) {
		t.Fatalf("sentinel apply is not idempotent!\nout1=%s\nout2=%s", string(out1), string(out2))
	}

	// When a real user returns, sentinel must be cleanly removed (NOT preserved as static user!)
	restoreResp := emptyResp
	restoreResp.StdUsers = []ProxyUserEntry{{Name: "u_22222222", Password: "pw-u2"}}
	out3, counts3, err := ApplyProxyUsersToJSON(out2, restoreResp, "")
	if err != nil {
		t.Fatalf("restore user apply failed: %v", err)
	}
	users3, _ := extractUsersAndRoutes(t, out3)
	if _, stillHasSentinel := users3[sentinelNobodyUser]; stillHasSentinel {
		t.Fatalf("sentinel user leaked after real users returned: %+v", users3)
	}
	if len(users3) != 1 || users3["u_22222222"] != "pw-u2" || counts3.StaticCount != 0 || counts3.StdCount != 1 {
		t.Fatalf("unexpected users/counts after restore: users=%+v counts=%+v", users3, counts3)
	}

	// Safety guard: when KeepLegacy=true and nothing resolves, still refuse empty user list
	keepLegacyEmpty := AgentProxyUsersResponse{
		InboundTag:     "anytls-443",
		KeepLegacy:     true,
		LegacyStdUsers: []string{"missing-legacy"},
		StdUsers:       []ProxyUserEntry{},
	}
	if _, _, err := ApplyProxyUsersToJSON(noStaticCfg, keepLegacyEmpty, ""); err == nil {
		t.Fatal("expected refusal when KeepLegacy=true produces empty user list")
	}
}

func TestApplyAndReload_FallbackWhenV2RayAPINotIncluded(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "anytls.json")
	orig := []byte(`{
  "inbounds": [
    {"type": "anytls", "tag": "anytls-443", "users": [{"name": "u_00000001", "password": "old-pw"}]}
  ]
}`)
	if err := os.WriteFile(cfgPath, orig, 0o640); err != nil {
		t.Fatalf("write orig: %v", err)
	}

	resp := AgentProxyUsersResponse{
		Hash:        "h-degraded",
		ServiceName: "sing-box",
		SingBoxBin:  "/usr/bin/sing-box",
		ConfigPath:  cfgPath,
		InboundTag:  "anytls-443",
		KeepLegacy:  false,
		StatsListen: "127.0.0.1:10085",
		StdUsers:    []ProxyUserEntry{{Name: "u_11111111", Password: "new-pw"}},
	}

	var checkCount, restartCount int
	applier := &ProxySyncApplier{
		LivenessWait: 5 * time.Millisecond,
		RunCmd: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if strings.HasSuffix(name, "sing-box") && len(args) >= 3 && args[0] == "check" {
				checkCount++
				b, _ := os.ReadFile(args[2])
				if strings.Contains(string(b), "v2ray_api") {
					return []byte("FATAL[0000] decode config: v2ray api is not included in this build, rebuild with -tags with_v2ray_api"), errors.New("exit 1")
				}
				return []byte("ok"), nil
			}
			if name == "systemctl" && len(args) >= 1 && args[0] == "restart" {
				restartCount++
				return []byte("ok"), nil
			}
			if name == "systemctl" && len(args) >= 1 && args[0] == "is-active" {
				return []byte("active\n"), nil
			}
			return []byte("ok"), nil
		},
	}

	counts, reloaded, err := applier.ApplyAndReload(context.Background(), resp)
	if err != nil {
		t.Fatalf("expected graceful fallback without error, got: %v", err)
	}
	if !reloaded || !counts.StatsDegraded || counts.StatsWarning == "" || counts.EffectiveStatsListen != "" {
		t.Fatalf("unexpected degraded counts/reloaded: reloaded=%v counts=%+v", reloaded, counts)
	}
	if checkCount != 2 || restartCount != 1 {
		t.Fatalf("expected 2 checks (with/without v2ray_api) and 1 restart, got checks=%d restarts=%d", checkCount, restartCount)
	}
	written, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(written), "v2ray_api") {
		t.Fatalf("fallback config must not contain v2ray_api: %s", string(written))
	}
	users, _ := extractUsersAndRoutes(t, written)
	if users["u_11111111"] != "new-pw" || users["u_00000001"] != "" {
		t.Fatalf("fallback must still apply AnyTLS user revocation/sync: %+v", users)
	}

	// Second apply with same response must be an idempotent no-op (no restart) while reporting StatsDegraded
	checkCount, restartCount = 0, 0
	counts2, reloaded2, err := applier.ApplyAndReload(context.Background(), resp)
	if err != nil || reloaded2 || !counts2.StatsDegraded || restartCount != 0 {
		t.Fatalf("expected idempotent degraded no-op, got reloaded=%v restarts=%d counts=%+v err=%v", reloaded2, restartCount, counts2, err)
	}
}

func TestProxySyncWorker_OnStatsAddrOrderingAndFailureIsolation(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "anytls.json")
	if err := os.WriteFile(cfgPath, []byte(`{
  "inbounds": [
    {"type": "anytls", "tag": "anytls-443", "users": [{"name": "u_11111111", "password": "pw1"}]}
  ]
}`), 0o640); err != nil {
		t.Fatalf("write cfg: %v", err)
	}

	var desiredResp AgentProxyUsersResponse
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(desiredResp)
	}))
	defer srv.Close()

	worker := NewProxySyncWorker(srv.URL, "tok", srv.Client())
	worker.applier.LivenessWait = 5 * time.Millisecond

	currentAddr := "127.0.0.1:10085"
	var beforeRestartSeenAddr string
	var onStatsCalls []string
	worker.onStatsAddr = func(addr string) {
		currentAddr = addr
		onStatsCalls = append(onStatsCalls, addr)
	}
	worker.applier.BeforeRestart = func(ctx context.Context) {
		beforeRestartSeenAddr = currentAddr
	}

	// Case 1: Port change 10085 -> 10086 succeeds -> BeforeRestart MUST see OLD addr (10085), then onStatsAddr gets NEW (10086)
	desiredResp = AgentProxyUsersResponse{
		Hash:        "h-port-change",
		ServiceName: "sing-box",
		SingBoxBin:  "/usr/bin/sing-box",
		ConfigPath:  cfgPath,
		InboundTag:  "anytls-443",
		StatsListen: "127.0.0.1:10086",
		StdUsers:    []ProxyUserEntry{{Name: "u_11111111", Password: "pw1"}},
	}
	worker.applier.RunCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) >= 1 && args[0] == "is-active" {
			return []byte("active\n"), nil
		}
		return []byte("ok"), nil
	}
	worker.syncOnce(context.Background())
	if beforeRestartSeenAddr != "127.0.0.1:10085" {
		t.Fatalf("BeforeRestart must poll OLD stats addr 127.0.0.1:10085, saw %q", beforeRestartSeenAddr)
	}
	if currentAddr != "127.0.0.1:10086" || len(onStatsCalls) != 1 {
		t.Fatalf("expected onStatsAddr called once with new addr after reload, current=%q calls=%v", currentAddr, onStatsCalls)
	}

	// Case 2: Next sync changes port to 10087 but sing-box check fails -> onStatsAddr MUST NOT be called!
	desiredResp.Hash = "h-fail"
	desiredResp.StatsListen = "127.0.0.1:10087"
	worker.applier.RunCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if strings.HasSuffix(name, "sing-box") {
			return []byte("syntax error"), errors.New("exit 1")
		}
		return []byte("ok"), nil
	}
	worker.syncOnce(context.Background())
	if currentAddr != "127.0.0.1:10086" || len(onStatsCalls) != 1 {
		t.Fatalf("failed ApplyAndReload must NOT mutate stats addr! current=%q calls=%v", currentAddr, onStatsCalls)
	}

	// Case 3: Degraded fallback (no with_v2ray_api) -> onStatsAddr called with "", status State="ok" & StatsDegraded=true
	desiredResp.Hash = "h-degraded-worker"
	desiredResp.StatsListen = "127.0.0.1:10088"
	worker.applier.RunCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if strings.HasSuffix(name, "sing-box") && len(args) >= 3 && args[0] == "check" {
			b, _ := os.ReadFile(args[2])
			if strings.Contains(string(b), "v2ray_api") {
				return []byte("v2ray api is not included in this build"), errors.New("exit 1")
			}
			return []byte("ok"), nil
		}
		if name == "systemctl" && len(args) >= 1 && args[0] == "is-active" {
			return []byte("active\n"), nil
		}
		return []byte("ok"), nil
	}
	worker.syncOnce(context.Background())
	if currentAddr != "" {
		t.Fatalf("expected degraded fallback to clear stats addr, got %q", currentAddr)
	}
	st := worker.StatusSnapshot()
	if st == nil || st.State != "ok" || !st.StatsDegraded || st.StatsWarning == "" || st.LastError != "" {
		t.Fatalf("unexpected degraded worker status: %+v", st)
	}
}
