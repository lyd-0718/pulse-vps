package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const sentinelNobodyUser = "__prism_nobody__"

var reManagedAnyTLSUser = regexp.MustCompile(`^u_[a-f0-9]{8}(_res)?$`)

type ApplyCounts struct {
	StdCount             int
	ResCount             int
	StaticCount          int
	LegacyCount          int
	EffectiveStatsListen string
	StatsDegraded        bool
	StatsWarning         string
}

func generateSentinelPassword() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func isV2RayAPIUnsupportedError(out []byte, err error) bool {
	combined := strings.ToLower(string(out))
	if err != nil {
		combined += " " + strings.ToLower(err.Error())
	}
	return strings.Contains(combined, "v2ray api is not included") ||
		strings.Contains(combined, "with_v2ray_api")
}

// CommandRunner executes external validation/reload commands. Overridden in unit tests.
type CommandRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

func defaultCommandRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

// stripJSONC strips // line comments, /* ... */ block comments, and trailing commas
// outside JSON strings so sing-box JSONC configs parse cleanly with encoding/json.
func stripJSONC(src []byte) []byte {
	// Pass 1: strip // and /* */ comments while preserving string literals verbatim.
	noComments := make([]byte, 0, len(src))
	inStr := false
	escaped := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inStr {
			noComments = append(noComments, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			noComments = append(noComments, c)
			continue
		}
		if c == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				i += 2
				for i < len(src) && src[i] != '\n' {
					i++
				}
				if i < len(src) && src[i] == '\n' {
					noComments = append(noComments, '\n')
				}
				continue
			}
			if src[i+1] == '*' {
				i += 2
				for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
					if src[i] == '\n' {
						noComments = append(noComments, '\n')
					}
					i++
				}
				i++ // skip closing '/'
				continue
			}
		}
		noComments = append(noComments, c)
	}

	// Pass 2: strip trailing commas immediately before } or ] (skipping whitespace).
	out := make([]byte, 0, len(noComments))
	inStr = false
	escaped = false
	for i := 0; i < len(noComments); i++ {
		c := noComments[i]
		if inStr {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(noComments) && (noComments[j] == ' ' || noComments[j] == '\t' || noComments[j] == '\r' || noComments[j] == '\n') {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

func loadLegacySidecar(path string) map[string]map[string]any {
	out := map[string]map[string]any{}
	if path == "" {
		return out
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		return map[string]map[string]any{}
	}
	return out
}

func saveLegacySidecar(path string, data map[string]map[string]any) {
	if path == "" || len(data) == 0 {
		return
	}
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Chmod(tmp, 0o600)
	_ = os.Rename(tmp, path)
}

func stringField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

// ApplyProxyUsersToJSON patches a sing-box JSON/JSONC configuration in-memory with strict
// safety invariants:
//   - Exactly 1 matching AnyTLS inbound by tag
//   - All non-managed static users (e.g. isp, corp-ecs, exit*) preserved verbatim
//   - Legacy users preserved or stripped cleanly via keepLegacy + local 0600 sidecar
//   - Global password & username uniqueness enforced across ALL users
//   - When manageRes=true, updates exact 1 outbound route rule (and exact 1 sniff auth_user rule
//     when resSniffAuthRule=true), writing ["__prism_nobody__"] if empty (NEVER [])
func ApplyProxyUsersToJSON(raw []byte, resp AgentProxyUsersResponse, legacyCachePath string) ([]byte, ApplyCounts, error) {
	var counts ApplyCounts
	if strings.TrimSpace(resp.InboundTag) == "" {
		return nil, counts, errors.New("empty inboundTag")
	}

	cleaned := stripJSONC(raw)
	dec := json.NewDecoder(bytes.NewReader(cleaned))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, counts, fmt.Errorf("parse sing-box config JSON failed: %w", err)
	}
	if root == nil {
		return nil, counts, errors.New("sing-box config root is null")
	}

	inboundsRaw, ok := root["inbounds"].([]any)
	if !ok {
		return nil, counts, errors.New("sing-box config missing inbounds array")
	}
	var targetInbound map[string]any
	matchCount := 0
	for _, item := range inboundsRaw {
		inb, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if stringField(inb, "tag") == resp.InboundTag {
			matchCount++
			targetInbound = inb
		}
	}
	if matchCount != 1 {
		return nil, counts, fmt.Errorf("expected exactly 1 inbound with tag %q, found %d", resp.InboundTag, matchCount)
	}
	if inbType := stringField(targetInbound, "type"); inbType != "anytls" {
		return nil, counts, fmt.Errorf("inbound %q has type %q, expected anytls", resp.InboundTag, inbType)
	}

	legacyStdSet := make(map[string]bool, len(resp.LegacyStdUsers))
	for _, u := range resp.LegacyStdUsers {
		if u != "" {
			legacyStdSet[u] = true
		}
	}
	legacyResSet := make(map[string]bool, len(resp.LegacyResUsers))
	if resp.ManageRes {
		for _, u := range resp.LegacyResUsers {
			if u != "" {
				legacyResSet[u] = true
			}
		}
	}

	staticUsers := make([]map[string]any, 0)
	liveLegacy := make(map[string]map[string]any)
	var existingSentinelPw string
	if existingUsers, ok := targetInbound["users"].([]any); ok {
		for _, item := range existingUsers {
			um, ok := item.(map[string]any)
			if !ok {
				continue
			}
			uname := stringField(um, "name")
			if uname == sentinelNobodyUser {
				if pw := stringField(um, "password"); pw != "" {
					existingSentinelPw = pw
				}
				continue
			}
			if reManagedAnyTLSUser.MatchString(uname) {
				continue
			}
			if legacyStdSet[uname] || legacyResSet[uname] {
				liveLegacy[uname] = um
				continue
			}
			staticUsers = append(staticUsers, um)
		}
	}

	// Merge live legacy entries into local sidecar ONLY when values actually changed,
	// so idempotent checks never touch disk unnecessarily.
	sidecar := loadLegacySidecar(legacyCachePath)
	sidecarDirty := false
	for k, v := range liveLegacy {
		if !reflect.DeepEqual(sidecar[k], v) {
			sidecar[k] = v
			sidecarDirty = true
		}
	}
	if sidecarDirty {
		saveLegacySidecar(legacyCachePath, sidecar)
	}

	finalUsers := make([]any, 0, len(staticUsers)+len(resp.LegacyStdUsers)+len(resp.LegacyResUsers)+len(resp.StdUsers)+len(resp.ResUsers))
	seenNames := make(map[string]bool)
	seenPasswords := make(map[string]string)

	appendUser := func(entry map[string]any) error {
		uname := stringField(entry, "name")
		pw := stringField(entry, "password")
		if pw == "" {
			return fmt.Errorf("user %q has empty password", uname)
		}
		if uname != "" {
			if seenNames[uname] {
				return fmt.Errorf("duplicate AnyTLS username %q", uname)
			}
			seenNames[uname] = true
		}
		if prev, dup := seenPasswords[pw]; dup {
			return fmt.Errorf("duplicate AnyTLS password detected between %q and %q", prev, uname)
		}
		seenPasswords[pw] = uname
		finalUsers = append(finalUsers, entry)
		return nil
	}

	// 1. Preserve all static specialty users verbatim.
	for _, u := range staticUsers {
		if err := appendUser(u); err != nil {
			return nil, counts, err
		}
		counts.StaticCount++
	}

	// 2. Include legacy users when keepLegacy == true.
	includedLegacyRes := make([]string, 0)
	if resp.KeepLegacy {
		addLegacy := func(names []string, trackRes bool) error {
			for _, lname := range names {
				entry, ok := liveLegacy[lname]
				if !ok {
					entry, ok = sidecar[lname]
				}
				if !ok || entry == nil {
					continue
				}
				if err := appendUser(entry); err != nil {
					return err
				}
				counts.LegacyCount++
				if trackRes {
					includedLegacyRes = append(includedLegacyRes, lname)
				}
			}
			return nil
		}
		if err := addLegacy(resp.LegacyStdUsers, false); err != nil {
			return nil, counts, err
		}
		if resp.ManageRes {
			if err := addLegacy(resp.LegacyResUsers, true); err != nil {
				return nil, counts, err
			}
		}
	}

	// 3. Append managed std users.
	for _, u := range resp.StdUsers {
		if err := appendUser(map[string]any{"name": u.Name, "password": u.Password}); err != nil {
			return nil, counts, err
		}
		counts.StdCount++
	}

	// 4. Append managed res users ONLY when manageRes == true.
	if resp.ManageRes {
		for _, u := range resp.ResUsers {
			if err := appendUser(map[string]any{"name": u.Name, "password": u.Password}); err != nil {
				return nil, counts, err
			}
			counts.ResCount++
		}
	}

	if len(finalUsers) == 0 {
		if len(resp.StdUsers) == 0 && !resp.KeepLegacy {
			pw := existingSentinelPw
			if pw == "" {
				var err error
				pw, err = generateSentinelPassword()
				if err != nil {
					return nil, counts, fmt.Errorf("generate sentinel password failed: %w", err)
				}
			}
			if err := appendUser(map[string]any{"name": sentinelNobodyUser, "password": pw}); err != nil {
				return nil, counts, err
			}
		} else {
			return nil, counts, errors.New("refusing to write empty AnyTLS user list")
		}
	}
	targetInbound["users"] = finalUsers

	// 5. Update residential route rules when manageRes == true.
	if resp.ManageRes {
		if strings.TrimSpace(resp.ResOutboundTag) == "" {
			return nil, counts, errors.New("manageRes enabled but resOutboundTag is empty")
		}
		routeObj, ok := root["route"].(map[string]any)
		if !ok {
			return nil, counts, errors.New("sing-box config missing route object")
		}
		rulesRaw, ok := routeObj["rules"].([]any)
		if !ok {
			return nil, counts, errors.New("sing-box config missing route.rules array")
		}

		var outboundRule map[string]any
		outboundMatches := 0
		var sniffRule map[string]any
		sniffMatches := 0

		for _, item := range rulesRaw {
			rm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if stringField(rm, "outbound") == resp.ResOutboundTag {
				outboundMatches++
				outboundRule = rm
			}
			if resp.ResSniffAuthRule && stringField(rm, "action") == "sniff" {
				if _, hasAuthUser := rm["auth_user"]; hasAuthUser {
					sniffMatches++
					sniffRule = rm
				}
			}
		}
		if outboundMatches != 1 {
			return nil, counts, fmt.Errorf("expected exactly 1 route rule with outbound %q, found %d", resp.ResOutboundTag, outboundMatches)
		}
		if resp.ResSniffAuthRule && sniffMatches != 1 {
			return nil, counts, fmt.Errorf("expected exactly 1 sniff route rule with auth_user, found %d", sniffMatches)
		}

		resAuth := make([]string, 0, len(includedLegacyRes)+len(resp.ResUsers))
		resAuth = append(resAuth, includedLegacyRes...)
		for _, u := range resp.ResUsers {
			resAuth = append(resAuth, u.Name)
		}
		if len(resAuth) == 0 {
			// NEVER write [] to sing-box auth_user: empty list matches everyone.
			resAuth = []string{sentinelNobodyUser}
		}
		outboundRule["auth_user"] = resAuth
		if resp.ResSniffAuthRule {
			sniffRule["auth_user"] = resAuth
		}
	}

	// 6. Configure local-only sing-box experimental.v2ray_api per-user byte stats
	// ONLY for managed per-member AnyTLS accounts (static accounts like in-socks / corp-ecs are excluded).
	if listenAddr := strings.TrimSpace(resp.StatsListen); listenAddr != "" {
		if !isLoopbackListenAddr(listenAddr) {
			return nil, counts, fmt.Errorf("statsListen %q must bind to loopback", listenAddr)
		}
		statsUsers := make([]string, 0, len(resp.StdUsers)+len(resp.ResUsers))
		for _, u := range resp.StdUsers {
			statsUsers = append(statsUsers, u.Name)
		}
		if resp.ManageRes {
			for _, u := range resp.ResUsers {
				statsUsers = append(statsUsers, u.Name)
			}
		}
		sort.Strings(statsUsers)

		expObj, _ := root["experimental"].(map[string]any)
		if expObj == nil {
			expObj = make(map[string]any)
			root["experimental"] = expObj
		}
		expObj["v2ray_api"] = map[string]any{
			"listen": listenAddr,
			"stats": map[string]any{
				"enabled": len(statsUsers) > 0,
				"users":   statsUsers,
			},
		}
	} else if expObj, ok := root["experimental"].(map[string]any); ok && expObj != nil {
		if _, had := expObj["v2ray_api"]; had {
			delete(expObj, "v2ray_api")
			if len(expObj) == 0 {
				delete(root, "experimental")
			}
		}
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		return nil, counts, fmt.Errorf("encode patched config failed: %w", err)
	}
	return buf.Bytes(), counts, nil
}

type fileOwnership struct {
	mode os.FileMode
	uid  int
	gid  int
	has  bool
}

func readFileOwnership(path string) (fileOwnership, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fileOwnership{}, err
	}
	own := fileOwnership{mode: info.Mode().Perm()}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		own.uid = int(st.Uid)
		own.gid = int(st.Gid)
		own.has = true
	}
	return own, nil
}

func writeFilePreserveOwnership(path string, data []byte, own fileOwnership) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, own.mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(own.mode); err != nil {
		_ = f.Close()
		return err
	}
	if own.has {
		// Best-effort chown; succeeds as root (production systemd), harmlessly ignored if unprivileged in tests.
		_ = f.Chown(own.uid, own.gid)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func writeOrigBackupIfMissing(origBakPath string, data []byte, own fileOwnership) {
	f, err := os.OpenFile(origBakPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, own.mode)
	if err != nil {
		return
	}
	_, _ = f.Write(data)
	_ = f.Chmod(own.mode)
	if own.has {
		_ = f.Chown(own.uid, own.gid)
	}
	_ = f.Sync()
	_ = f.Close()
}

// ProxySyncApplier handles atomic config patching, sing-box validation, systemd reload,
// liveness verification, and automatic rollback.
type ProxySyncApplier struct {
	RunCmd        CommandRunner
	LivenessWait  time.Duration
	BeforeRestart func(ctx context.Context)
}

func NewProxySyncApplier() *ProxySyncApplier {
	return &ProxySyncApplier{
		RunCmd:       defaultCommandRunner,
		LivenessWait: 3 * time.Second,
	}
}

func (a *ProxySyncApplier) run(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	runner := a.RunCmd
	if runner == nil {
		runner = defaultCommandRunner
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return runner(cctx, name, args...)
}

// ApplyAndReload executes the 4-step safe config sync:
//  1. Backup original + latest config and write temp config preserving uid:gid & mode
//  2. Validate with `<singBoxBin> check -c <tmp>`
//  3. Atomic rename over target config
//  4. `systemctl reload-or-restart <serviceName>` + wait + `systemctl is-active`,
//     with automatic rollback to backup on any failure after step 3.
func (a *ProxySyncApplier) ApplyAndReload(ctx context.Context, resp AgentProxyUsersResponse) (ApplyCounts, bool, error) {
	var counts ApplyCounts
	cfgPath := filepath.Clean(strings.TrimSpace(resp.ConfigPath))
	if cfgPath == "" || !strings.HasPrefix(cfgPath, "/") {
		return counts, false, errors.New("invalid configPath")
	}
	if strings.TrimSpace(resp.SingBoxBin) == "" || strings.TrimSpace(resp.ServiceName) == "" {
		return counts, false, errors.New("missing singBoxBin or serviceName")
	}

	own, err := readFileOwnership(cfgPath)
	if err != nil {
		return counts, false, fmt.Errorf("stat %s failed: %w", cfgPath, err)
	}
	existingRaw, err := os.ReadFile(cfgPath)
	if err != nil {
		return counts, false, fmt.Errorf("read %s failed: %w", cfgPath, err)
	}

	// Store sidecar with a .bak suffix (NEVER .json!) so sing-box directory mode (-C /etc/sing-box)
	// never tries to parse it as a sing-box configuration file. Migrate any legacy .prism-legacy.json.
	legacyCachePath := cfgPath + ".prism.legacy.bak"
	oldSidecarPath := cfgPath + ".prism-legacy.json"
	if _, err := os.Stat(oldSidecarPath); err == nil {
		if _, err2 := os.Stat(legacyCachePath); os.IsNotExist(err2) {
			_ = os.Rename(oldSidecarPath, legacyCachePath)
			_ = os.Chmod(legacyCachePath, 0o600)
		} else {
			_ = os.Remove(oldSidecarPath)
		}
	}
	patched, counts, err := ApplyProxyUsersToJSON(existingRaw, resp, legacyCachePath)
	if err != nil {
		return counts, false, err
	}
	counts.EffectiveStatsListen = strings.TrimSpace(resp.StatsListen)

	// Idempotent no-op: if config already matches byte-for-byte (e.g. after agent restart), skip reload!
	if bytes.Equal(patched, existingRaw) {
		return counts, false, nil
	}

	origBakPath := cfgPath + ".prism.orig.bak"
	bakPath := cfgPath + ".prism.bak"
	tmpPath := cfgPath + ".prism.tmp"

	writeOrigBackupIfMissing(origBakPath, existingRaw, own)
	if err := writeFilePreserveOwnership(bakPath, existingRaw, own); err != nil {
		return counts, false, fmt.Errorf("write backup %s failed: %w", bakPath, err)
	}
	if err := writeFilePreserveOwnership(tmpPath, patched, own); err != nil {
		return counts, false, fmt.Errorf("write temp config %s failed: %w", tmpPath, err)
	}

	// Step 2: Validate with sing-box check BEFORE touching live config.
	if out, err := a.run(ctx, 10*time.Second, resp.SingBoxBin, "check", "-c", tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		if strings.TrimSpace(resp.StatsListen) != "" && isV2RayAPIUnsupportedError(out, err) {
			// Graceful fallback: sing-box binary was built without -tags with_v2ray_api.
			// Never block AnyTLS credential revocation/sync because of traffic stats!
			warnMsg := fmt.Sprintf("sing-box 未编译 with_v2ray_api，已降级关闭流量统计并完成账号同步 (%s)", trimErrOutput(out))
			if runes := []rune(warnMsg); len(runes) > 200 {
				warnMsg = string(runes[:200]) + "..."
			}
			fallbackResp := resp
			fallbackResp.StatsListen = ""
			fbPatched, fbCounts, fbErr := ApplyProxyUsersToJSON(existingRaw, fallbackResp, legacyCachePath)
			if fbErr != nil {
				return counts, false, fbErr
			}
			fbCounts.EffectiveStatsListen = ""
			fbCounts.StatsDegraded = true
			fbCounts.StatsWarning = warnMsg
			counts = fbCounts
			if bytes.Equal(fbPatched, existingRaw) {
				return counts, false, nil
			}
			if werr := writeFilePreserveOwnership(tmpPath, fbPatched, own); werr != nil {
				return counts, false, fmt.Errorf("write fallback temp config %s failed: %w", tmpPath, werr)
			}
			if fbOut, fbCheckErr := a.run(ctx, 10*time.Second, resp.SingBoxBin, "check", "-c", tmpPath); fbCheckErr != nil {
				_ = os.Remove(tmpPath)
				return counts, false, fmt.Errorf("sing-box fallback check failed: %v (%s)", fbCheckErr, trimErrOutput(fbOut))
			}
		} else {
			return counts, false, fmt.Errorf("sing-box check failed: %v (%s)", err, trimErrOutput(out))
		}
	}

	// Step 3: Atomic replace.
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		_ = os.Remove(tmpPath)
		return counts, false, fmt.Errorf("atomic rename failed: %w", err)
	}

	rollback := func(cause error) error {
		rbTmp := cfgPath + ".prism.rollback.tmp"
		if werr := writeFilePreserveOwnership(rbTmp, existingRaw, own); werr == nil {
			_ = os.Rename(rbTmp, cfgPath)
		}
		_, _ = a.run(context.Background(), 15*time.Second, "systemctl", "restart", resp.ServiceName)
		return fmt.Errorf("%w (rolled back to previous config)", cause)
	}

	// Step 4: Flush final per-user stats before clean restart so zero bytes are lost on reload.
	if a.BeforeRestart != nil {
		a.BeforeRestart(ctx)
	}

	// Clean restart (NOT SIGHUP reload!) so:
	//   1. Any -C directory config errors fail startup loudly instead of silently keeping stale memory;
	//   2. Revoked users' pooled AnyTLS TCP sessions are terminated immediately;
	//   3. Active clients receive TCP FIN/RST and reconnect in <200ms without dangling zombie pools.
	if out, err := a.run(ctx, 15*time.Second, "systemctl", "restart", resp.ServiceName); err != nil {
		return counts, false, rollback(fmt.Errorf("systemctl restart failed: %v (%s)", err, trimErrOutput(out)))
	}

	waitDur := a.LivenessWait
	if waitDur > 0 {
		select {
		case <-time.After(waitDur):
		case <-ctx.Done():
			return counts, false, ctx.Err()
		}
	}

	out, err := a.run(ctx, 8*time.Second, "systemctl", "is-active", resp.ServiceName)
	if err != nil || strings.TrimSpace(string(out)) != "active" {
		return counts, false, rollback(fmt.Errorf("service %s not active after reload (state=%q err=%v)", resp.ServiceName, strings.TrimSpace(string(out)), err))
	}

	return counts, true, nil
}

func trimErrOutput(b []byte) string {
	s := strings.TrimSpace(string(b))
	s = strings.ReplaceAll(s, "\n", " | ")
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

// ProxySyncWorker runs a single-concurrency background loop triggered by heartbeat hash changes.
type ProxySyncWorker struct {
	serverURL   string
	token       string
	httpClient  *http.Client
	applier     *ProxySyncApplier
	onStatsAddr func(addr string)

	wakeCh chan struct{}

	mu             sync.Mutex
	desiredHash    string
	appliedHash    string
	lastFailedHash string
	failCount      int
	nextRetryAt    time.Time
	status         *ProxySyncStatus
}

func NewProxySyncWorker(serverURL, token string, httpClient *http.Client) *ProxySyncWorker {
	return &ProxySyncWorker{
		serverURL:  strings.TrimRight(serverURL, "/"),
		token:      token,
		httpClient: httpClient,
		applier:    NewProxySyncApplier(),
		wakeCh:     make(chan struct{}, 1),
	}
}

func (w *ProxySyncWorker) StatusSnapshot() *ProxySyncStatus {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.status == nil {
		return nil
	}
	cp := *w.status
	return &cp
}

func (w *ProxySyncWorker) NotifyHash(hash string) {
	if w == nil {
		return
	}
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return
	}
	now := time.Now()
	w.mu.Lock()
	w.desiredHash = hash
	if hash == w.appliedHash {
		w.mu.Unlock()
		return
	}
	if hash == w.lastFailedHash && now.Before(w.nextRetryAt) {
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()

	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

func (w *ProxySyncWorker) Start(ctx context.Context) {
	if w == nil {
		return
	}
	go func() {
		for {
			select {
			case <-w.wakeCh:
				w.syncOnce(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (w *ProxySyncWorker) fetchProxyUsers(ctx context.Context) (*AgentProxyUsersResponse, error) {
	endpoint := w.serverURL + "/api/agent/proxy-users"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+w.token)

	resp, err := w.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, trimErrOutput(raw))
	}
	var parsed AgentProxyUsersResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode proxy-users failed: %w", err)
	}
	return &parsed, nil
}

func (w *ProxySyncWorker) syncOnce(ctx context.Context) {
	nowMs := time.Now().UnixMilli()
	pullCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	resp, err := w.fetchProxyUsers(pullCtx)
	cancel()
	if err != nil {
		w.recordFailure("", nowMs, fmt.Errorf("fetch proxy-users: %w", err))
		return
	}

	counts, reloaded, err := w.applier.ApplyAndReload(ctx, *resp)
	if err != nil {
		w.recordFailure(resp.Hash, nowMs, err)
		return
	}

	if w.onStatsAddr != nil {
		w.onStatsAddr(counts.EffectiveStatsListen)
	}

	doneMs := time.Now().UnixMilli()
	w.mu.Lock()
	w.appliedHash = resp.Hash
	w.lastFailedHash = ""
	w.failCount = 0
	w.nextRetryAt = time.Time{}
	w.status = &ProxySyncStatus{
		State:         "ok",
		AppliedHash:   resp.Hash,
		AppliedAt:     doneMs,
		StdCount:      counts.StdCount,
		ResCount:      counts.ResCount,
		StaticCount:   counts.StaticCount,
		KeepLegacy:    resp.KeepLegacy,
		StatsDegraded: counts.StatsDegraded,
		StatsWarning:  counts.StatsWarning,
		LastError:     "",
		LastAttemptAt: doneMs,
	}
	w.mu.Unlock()

	action := "unchanged"
	if reloaded {
		action = "reloaded"
	}
	if counts.StatsDegraded {
		log.Printf("proxysync %s ok with stats degraded (hash=%s std=%d res=%d static=%d keepLegacy=%v warning=%s)",
			action, shortHash(resp.Hash), counts.StdCount, counts.ResCount, counts.StaticCount, resp.KeepLegacy, counts.StatsWarning)
	} else {
		log.Printf("proxysync %s ok (hash=%s std=%d res=%d static=%d keepLegacy=%v)",
			action, shortHash(resp.Hash), counts.StdCount, counts.ResCount, counts.StaticCount, resp.KeepLegacy)
	}
}

func (w *ProxySyncWorker) recordFailure(hash string, attemptMs int64, err error) {
	errMsg := err.Error()
	if len(errMsg) > 240 {
		errMsg = errMsg[:240] + "..."
	}
	log.Printf("proxysync error (hash=%s): %s", shortHash(hash), errMsg)

	w.mu.Lock()
	defer w.mu.Unlock()
	targetHash := hash
	if targetHash == "" {
		targetHash = w.desiredHash
	}
	if targetHash == w.lastFailedHash {
		w.failCount++
	} else {
		w.lastFailedHash = targetHash
		w.failCount = 1
	}
	backoff := 10 * time.Second
	switch {
	case w.failCount >= 4:
		backoff = 300 * time.Second
	case w.failCount == 3:
		backoff = 60 * time.Second
	case w.failCount == 2:
		backoff = 30 * time.Second
	}
	w.nextRetryAt = time.Now().Add(backoff)

	prevAppliedHash := w.appliedHash
	var prevAppliedAt int64
	var prevStd, prevRes, prevStatic int
	var prevKeepLegacy bool
	var prevStatsDegraded bool
	var prevStatsWarning string
	if w.status != nil {
		prevAppliedAt = w.status.AppliedAt
		prevStd = w.status.StdCount
		prevRes = w.status.ResCount
		prevStatic = w.status.StaticCount
		prevKeepLegacy = w.status.KeepLegacy
		prevStatsDegraded = w.status.StatsDegraded
		prevStatsWarning = w.status.StatsWarning
	}
	w.status = &ProxySyncStatus{
		State:         "error",
		AppliedHash:   prevAppliedHash,
		AppliedAt:     prevAppliedAt,
		StdCount:      prevStd,
		ResCount:      prevRes,
		StaticCount:   prevStatic,
		KeepLegacy:    prevKeepLegacy,
		StatsDegraded: prevStatsDegraded,
		StatsWarning:  prevStatsWarning,
		LastError:     errMsg,
		LastAttemptAt: attemptMs,
	}
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}
