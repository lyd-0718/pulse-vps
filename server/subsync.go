package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type SubSyncConfig struct {
	WorkerURL string
	SyncToken string
}

func SubSyncConfigFromEnv() SubSyncConfig {
	return SubSyncConfig{
		WorkerURL: strings.TrimRight(strings.TrimSpace(os.Getenv("SUB_WORKER_URL")), "/"),
		SyncToken: strings.TrimSpace(os.Getenv("SUB_SYNC_TOKEN")),
	}
}

func (c SubSyncConfig) Enabled() bool {
	return c.WorkerURL != "" && c.SyncToken != ""
}

type workerProfileCreds struct {
	Std string `json:"std"`
	Res string `json:"res"`
}

type workerProfileUsage struct {
	Up     int64 `json:"up"`
	Down   int64 `json:"down"`
	Total  int64 `json:"total"`
	Expire int64 `json:"expire"`
}

type workerProfilePayload struct {
	ID      string              `json:"id"`
	Name    string              `json:"name"`
	Token   string              `json:"token"`
	Enabled bool                `json:"enabled"`
	RoleID  string              `json:"roleId"`
	Note    string              `json:"note"`
	Creds   *workerProfileCreds `json:"creds,omitempty"`
	Usage   *workerProfileUsage `json:"usage,omitempty"`
}

type SubSyncClient struct {
	cfg            SubSyncConfig
	store          *Store
	httpClient     *http.Client
	usageThrottler *UsageSyncThrottler

	wakeCh  chan struct{}
	running atomic.Bool

	syncMu  sync.Mutex // serializes PUT /api/internal/profiles calls
	waitMu  sync.Mutex
	waiters []chan error

	cacheMu        sync.RWMutex
	cachedRoles    []SubRoleDto
	cachedManaged  bool
	rolesFetchedAt time.Time
}

func NewSubSyncClient(cfg SubSyncConfig, store *Store) *SubSyncClient {
	return &SubSyncClient{
		cfg:   cfg,
		store: store,
		httpClient: &http.Client{
			Timeout: 12 * time.Second,
		},
		usageThrottler: NewUsageSyncThrottler(),
		wakeCh:         make(chan struct{}, 1),
	}
}

func (c *SubSyncClient) Enabled() bool {
	return c != nil && c.cfg.Enabled()
}

func (c *SubSyncClient) WorkerURL() string {
	if c == nil {
		return ""
	}
	return c.cfg.WorkerURL
}

func (c *SubSyncClient) CachedWorkerManaged() bool {
	if c == nil {
		return false
	}
	c.cacheMu.RLock()
	defer c.cacheMu.RUnlock()
	return c.cachedManaged
}

func (c *SubSyncClient) Start(ctx context.Context) {
	if !c.Enabled() {
		return
	}
	if !c.running.CompareAndSwap(false, true) {
		return
	}
	go c.loop(ctx)
}

func (c *SubSyncClient) loop(ctx context.Context) {
	defer c.running.Store(false)
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()

	failStreak := 0
	var nextRetryAt time.Time

	runSync := func() {
		syncCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		_, _, err := c.SyncNow(syncCtx, nil, false)
		cancel()
		if err != nil {
			failStreak++
			backoff := time.Duration(failStreak) * 60 * time.Second
			if backoff > 5*time.Minute {
				backoff = 5 * time.Minute
			}
			nextRetryAt = time.Now().Add(backoff)
			log.Printf("sub-worker sync failed (attempt %d): %v", failStreak, err)
		} else {
			failStreak = 0
			nextRetryAt = time.Time{}
		}
		c.notifyWaiters(err)
	}

	// If database already has unsynced mutations on startup, attempt an initial sync.
	if c.store != nil && c.store.GetSetting("sub_sync_dirty") == "1" {
		runSync()
	}

	for {
		select {
		case <-ctx.Done():
			c.notifyWaiters(ctx.Err())
			return
		case <-c.wakeCh:
			failStreak = 0
			nextRetryAt = time.Time{}
			runSync()
		case <-ticker.C:
			if c.store == nil {
				continue
			}
			dirty := c.store.GetSetting("sub_sync_dirty") == "1"
			pendingUsage := c.usageThrottler != nil && c.usageThrottler.HasPendingExceeded(time.Now())
			if !dirty && !pendingUsage {
				continue
			}
			if !nextRetryAt.IsZero() && time.Now().Before(nextRetryAt) {
				continue
			}
			runSync()
		}
	}
}

func (c *SubSyncClient) notifyWaiters(err error) {
	c.waitMu.Lock()
	list := c.waiters
	c.waiters = nil
	c.waitMu.Unlock()
	for _, ch := range list {
		select {
		case ch <- err:
		default:
		}
	}
}

func (c *SubSyncClient) TriggerAsync() {
	if !c.Enabled() {
		return
	}
	select {
	case c.wakeCh <- struct{}{}:
	default:
	}
}

// TriggerAndWait wakes the background sync goroutine and waits up to maxWait for completion.
// It never holds a SQLite transaction and degrades gracefully to async background retry on timeout.
func (c *SubSyncClient) TriggerAndWait(ctx context.Context, maxWait time.Duration) error {
	if !c.Enabled() {
		return nil
	}
	if maxWait <= 0 {
		maxWait = 1500 * time.Millisecond
	}
	if !c.running.Load() {
		syncCtx, cancel := context.WithTimeout(ctx, maxWait)
		defer cancel()
		_, _, err := c.SyncNow(syncCtx, nil, false)
		return err
	}

	ch := make(chan error, 1)
	c.waitMu.Lock()
	c.waiters = append(c.waiters, ch)
	c.waitMu.Unlock()

	c.TriggerAsync()

	timer := time.NewTimer(maxWait)
	defer timer.Stop()
	select {
	case err := <-ch:
		return err
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return nil
	}
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen])
}

func (c *SubSyncClient) doRequest(ctx context.Context, method, path string, body any, dst any) (int, error) {
	if !c.Enabled() {
		return 0, errors.New("订阅 Worker 尚未配置（缺少 SUB_WORKER_URL 或 SUB_SYNC_TOKEN）")
	}
	var reqBody io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reqBody = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.WorkerURL+path, reqBody)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.SyncToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errBody struct {
			Msg   string `json:"msg"`
			Error string `json:"error"`
		}
		_ = json.Unmarshal(respBytes, &errBody)
		msg := strings.TrimSpace(errBody.Msg)
		if msg == "" {
			msg = strings.TrimSpace(errBody.Error)
		}
		if msg == "" {
			msg = strings.TrimSpace(string(respBytes))
		}
		if len(msg) > 240 {
			msg = msg[:240]
		}
		return resp.StatusCode, fmt.Errorf("worker HTTP %d: %s", resp.StatusCode, msg)
	}
	if dst != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, dst); err != nil {
			return resp.StatusCode, fmt.Errorf("worker response decode failed: %w", err)
		}
	}
	return resp.StatusCode, nil
}

// SyncNow pushes the full SQLite members snapshot to cf-sub-worker /api/internal/profiles.
// Must NEVER be called while a SQLite write transaction is open (db.SetMaxOpenConns(1)).
func (c *SubSyncClient) SyncNow(ctx context.Context, migrateHits map[string]string, allowEmpty bool) (string, int, error) {
	if !c.Enabled() {
		return "", 0, errors.New("订阅 Worker 未配置")
	}
	c.syncMu.Lock()
	defer c.syncMu.Unlock()

	members, err := c.store.ListMembersRaw()
	if err != nil {
		return "", 0, err
	}

	now := time.Now()
	cycleKey := trafficCycleKey(now)
	defaultQuotaGB := c.store.DefaultMemberQuotaGB()
	trafficMap, _ := c.store.LoadCycleTrafficMap(cycleKey)
	usedByMember := make(map[string]int64, len(members))

	profiles := make([]workerProfilePayload, 0, len(members))
	for _, m := range members {
		note := m.email
		if note == "" {
			note = m.notes
		}
		rawUsage := trafficMap[m.id]
		effGB := ResolveEffectiveQuotaGB(m.quotaGb, defaultQuotaGB)
		totalBytes := QuotaGBToBytes(effGB)
		usedByMember[m.id] = rawUsage.TotalBytes()

		rec := workerProfilePayload{
			ID:      m.id,
			Name:    truncateRunes(m.name, 40),
			Token:   m.subToken,
			Enabled: m.status == "active",
			RoleID:  m.roleID,
			Note:    truncateRunes(note, 80),
			Usage: &workerProfileUsage{
				Up:     satAddInt64(rawUsage.StdUp, rawUsage.ResUp),
				Down:   satAddInt64(rawUsage.StdDown, rawUsage.ResDown),
				Total:  totalBytes,
				Expire: 0,
			},
		}
		if m.proxyPassStd != "" || m.proxyPassRes != "" {
			rec.Creds = &workerProfileCreds{
				Std: m.proxyPassStd,
				Res: m.proxyPassRes,
			}
		}
		profiles = append(profiles, rec)
	}

	payload := map[string]any{
		"profiles":   profiles,
		"allowEmpty": allowEmpty,
	}
	if len(migrateHits) > 0 {
		payload["migrateHits"] = migrateHits
	}

	var resp struct {
		OK           bool   `json:"ok"`
		Count        int    `json:"count"`
		Hash         string `json:"hash"`
		MigratedHits int    `json:"migratedHits"`
		Msg          string `json:"msg"`
	}
	_, err = c.doRequest(ctx, http.MethodPut, "/api/internal/profiles", payload, &resp)
	if err != nil {
		_ = c.store.UpdateSettings(map[string]string{
			"sub_sync_dirty":    "1",
			"sub_sync_last_err": truncateRunes(err.Error(), 240),
		})
		return "", 0, err
	}
	if !resp.OK {
		msg := resp.Msg
		if msg == "" {
			msg = "worker 返回同步失败"
		}
		_ = c.store.UpdateSettings(map[string]string{
			"sub_sync_dirty":    "1",
			"sub_sync_last_err": truncateRunes(msg, 240),
		})
		return "", 0, errors.New(msg)
	}

	nowStr := strconv.FormatInt(time.Now().UnixMilli(), 10)
	_ = c.store.UpdateSettings(map[string]string{
		"sub_sync_dirty":    "0",
		"sub_sync_hash":     resp.Hash,
		"sub_sync_last_at":  nowStr,
		"sub_sync_last_err": "",
	})
	if c.usageThrottler != nil {
		c.usageThrottler.RecordSynced(cycleKey, usedByMember, now)
	}
	return resp.Hash, resp.Count, nil
}

func (c *SubSyncClient) FetchRoles(ctx context.Context, forceRefresh bool) ([]SubRoleDto, bool, error) {
	if !c.Enabled() {
		return []SubRoleDto{}, false, nil
	}
	if !forceRefresh {
		c.cacheMu.RLock()
		if len(c.cachedRoles) > 0 && time.Since(c.rolesFetchedAt) < 30*time.Second {
			roles := append([]SubRoleDto(nil), c.cachedRoles...)
			managed := c.cachedManaged
			c.cacheMu.RUnlock()
			return roles, managed, nil
		}
		c.cacheMu.RUnlock()
	}

	var resp struct {
		OK      bool         `json:"ok"`
		Managed bool         `json:"managed"`
		Roles   []SubRoleDto `json:"roles"`
	}
	if _, err := c.doRequest(ctx, http.MethodGet, "/api/internal/roles", nil, &resp); err != nil {
		c.cacheMu.RLock()
		fallback := append([]SubRoleDto(nil), c.cachedRoles...)
		managed := c.cachedManaged
		c.cacheMu.RUnlock()
		return fallback, managed, err
	}
	if resp.Roles == nil {
		resp.Roles = []SubRoleDto{}
	}
	c.cacheMu.Lock()
	c.cachedRoles = append([]SubRoleDto(nil), resp.Roles...)
	c.cachedManaged = resp.Managed
	c.rolesFetchedAt = time.Now()
	c.cacheMu.Unlock()
	return resp.Roles, resp.Managed, nil
}

func (c *SubSyncClient) FetchLegacyProfiles(ctx context.Context) ([]LegacyProfileDto, bool, error) {
	if !c.Enabled() {
		return nil, false, errors.New("订阅 Worker 未配置")
	}
	var resp struct {
		OK       bool `json:"ok"`
		Managed  bool `json:"managed"`
		Profiles []struct {
			ID       string          `json:"id"`
			Name     string          `json:"name"`
			Token    string          `json:"token"`
			Enabled  *bool           `json:"enabled"`
			RoleID   string          `json:"roleId"`
			Mode     string          `json:"mode"`
			Note     string          `json:"note"`
			Policies json.RawMessage `json:"policies"`
		} `json:"profiles"`
	}
	if _, err := c.doRequest(ctx, http.MethodGet, "/api/internal/profiles", nil, &resp); err != nil {
		return nil, false, err
	}
	out := make([]LegacyProfileDto, 0, len(resp.Profiles))
	for _, p := range resp.Profiles {
		enabled := true
		if p.Enabled != nil {
			enabled = *p.Enabled
		}
		trimmedPol := bytes.TrimSpace(p.Policies)
		hasCustomPols := len(trimmedPol) > 2 && trimmedPol[0] == '['
		out = append(out, LegacyProfileDto{
			ID:            p.ID,
			Name:          p.Name,
			Token:         p.Token,
			Enabled:       enabled,
			RoleID:        p.RoleID,
			Mode:          p.Mode,
			Note:          p.Note,
			HasCustomPols: hasCustomPols,
		})
	}
	return out, resp.Managed, nil
}

func (c *SubSyncClient) FetchMemberHits(ctx context.Context, memberID string) ([]SubHitDto, error) {
	if !c.Enabled() {
		return []SubHitDto{}, errors.New("订阅 Worker 未配置")
	}
	var resp struct {
		OK   bool        `json:"ok"`
		ID   string      `json:"id"`
		Hits []SubHitDto `json:"hits"`
	}
	q := "/api/internal/hits?id=" + url.QueryEscape(memberID)
	if _, err := c.doRequest(ctx, http.MethodGet, q, nil, &resp); err != nil {
		return nil, err
	}
	if resp.Hits == nil {
		return []SubHitDto{}, nil
	}
	return resp.Hits, nil
}

func (c *SubSyncClient) FetchBatchHits(ctx context.Context, memberIDs []string) (map[string][]SubHitDto, error) {
	if !c.Enabled() {
		return map[string][]SubHitDto{}, errors.New("订阅 Worker 未配置")
	}
	var resp struct {
		OK   bool                   `json:"ok"`
		Hits map[string][]SubHitDto `json:"hits"`
	}
	q := "/api/internal/hits"
	if len(memberIDs) > 0 {
		q += "?ids=" + url.QueryEscape(strings.Join(memberIDs, ","))
	}
	if _, err := c.doRequest(ctx, http.MethodGet, q, nil, &resp); err != nil {
		return nil, err
	}
	if resp.Hits == nil {
		return map[string][]SubHitDto{}, nil
	}
	return resp.Hits, nil
}

// MintEmbedSSOURL generates a 30-second stateless HMAC-SHA256 SSO ticket compatible with
// cf-sub-worker's GET /admin/sso?ticket=<expMs>.<nonceHex>.<b64uSig>.
func (c *SubSyncClient) MintEmbedSSOURL() (EmbedSessionResponse, error) {
	if !c.Enabled() {
		return EmbedSessionResponse{Configured: false}, errors.New("订阅 Worker 尚未配置 SUB_WORKER_URL 或 SUB_SYNC_TOKEN")
	}
	expMs := time.Now().Add(30 * time.Second).UnixMilli()
	nonceBuf := make([]byte, 16)
	if _, err := rand.Read(nonceBuf); err != nil {
		return EmbedSessionResponse{}, err
	}
	nonceHex := hex.EncodeToString(nonceBuf)
	msg := fmt.Sprintf("sso:%d:%s", expMs, nonceHex)
	mac := hmac.New(sha256.New, []byte(c.cfg.SyncToken))
	mac.Write([]byte(msg))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	ticket := fmt.Sprintf("%d.%s.%s", expMs, nonceHex, sig)
	return EmbedSessionResponse{
		URL:        c.cfg.WorkerURL + "/admin/sso?ticket=" + url.QueryEscape(ticket),
		DirectURL:  c.cfg.WorkerURL + "/admin",
		ExpiresAt:  expMs,
		Configured: true,
	}, nil
}
