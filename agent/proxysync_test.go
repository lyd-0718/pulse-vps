package main

import (
	"context"
	"encoding/json"
	"errors"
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
