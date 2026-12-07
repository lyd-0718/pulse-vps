package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	larkOAuthStateCookie = "prism_oauth_state"
	memberSessionCookie  = "prism_member_sess"
	memberSessionTTL     = 7 * 24 * time.Hour
)

type LarkConfig struct {
	AppID               string
	AppSecret           string
	TenantKey           string
	PublicOrigin        string
	AllowedEmailDomains []string
	BaseURL             string
	AuthURL             string
	HTTPClient          *http.Client
}

func LarkConfigFromEnv() *LarkConfig {
	var domains []string
	if raw := strings.TrimSpace(os.Getenv("LARK_ALLOWED_EMAIL_DOMAINS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			d := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(part), "@"))
			if d != "" {
				domains = append(domains, d)
			}
		}
	}
	return &LarkConfig{
		AppID:               strings.TrimSpace(os.Getenv("LARK_APP_ID")),
		AppSecret:           strings.TrimSpace(os.Getenv("LARK_APP_SECRET")),
		TenantKey:           strings.TrimSpace(os.Getenv("LARK_TENANT_KEY")),
		PublicOrigin:        strings.TrimRight(strings.TrimSpace(os.Getenv("PRISM_PUBLIC_ORIGIN")), "/"),
		AllowedEmailDomains: domains,
		BaseURL:             strings.TrimRight(envOr("LARK_BASE_URL", "https://open.larksuite.com"), "/"),
		AuthURL:             strings.TrimRight(envOr("LARK_AUTH_URL", "https://accounts.larksuite.com"), "/"),
		HTTPClient:          &http.Client{Timeout: 12 * time.Second},
	}
}

// Enabled enforces strict non-empty configuration for AppID, AppSecret, TenantKey, and PublicOrigin
// to eliminate empty-string tenant comparison bypasses and dynamic redirect_uri tampering.
func (c *LarkConfig) Enabled() bool {
	return c != nil &&
		c.AppID != "" &&
		c.AppSecret != "" &&
		c.TenantKey != "" &&
		c.PublicOrigin != ""
}

func (c *LarkConfig) MissingFields() []string {
	if c == nil {
		return nil
	}
	anySet := c.AppID != "" || c.AppSecret != "" || c.TenantKey != ""
	if !anySet || c.Enabled() {
		return nil
	}
	var missing []string
	if c.AppID == "" {
		missing = append(missing, "LARK_APP_ID")
	}
	if c.AppSecret == "" {
		missing = append(missing, "LARK_APP_SECRET")
	}
	if c.TenantKey == "" {
		missing = append(missing, "LARK_TENANT_KEY")
	}
	if c.PublicOrigin == "" {
		missing = append(missing, "PRISM_PUBLIC_ORIGIN")
	}
	return missing
}

func (c *LarkConfig) RedirectURI() string {
	return c.PublicOrigin + "/api/auth/lark/callback"
}

func (c *LarkConfig) IsEmailDomainAllowed(email string) bool {
	email = normalizeEmail(email)
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return false
	}
	domain := email[at+1:]
	if len(c.AllowedEmailDomains) == 0 {
		return true
	}
	for _, allowed := range c.AllowedEmailDomains {
		if domain == allowed {
			return true
		}
	}
	return false
}

func (c *LarkConfig) AllowedDomainsString() string {
	if c == nil || len(c.AllowedEmailDomains) == 0 {
		return ""
	}
	return strings.Join(c.AllowedEmailDomains, ",")
}

func (c *LarkConfig) client() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 12 * time.Second}
}

type larkUserProfile struct {
	OpenID    string
	UnionID   string
	TenantKey string
	Name      string
	Email     string
	AvatarURL string
}

func (c *LarkConfig) exchangeCode(ctx context.Context, code, codeVerifier string) (string, error) {
	payload := map[string]string{
		"grant_type":    "authorization_code",
		"client_id":     c.AppID,
		"client_secret": c.AppSecret,
		"code":          code,
		"redirect_uri":  c.RedirectURI(),
		"code_verifier": codeVerifier,
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/open-apis/authen/v2/oauth/token", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := c.client().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("lark token HTTP %d", resp.StatusCode)
	}
	// Lark OAuth v2 returns flat top-level JSON: {"code": 0, "access_token": "..."} (no data wrapper).
	var parsed struct {
		Code             int    `json:"code"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
		AccessToken      string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("lark token decode failed: %w", err)
	}
	if parsed.Code != 0 || parsed.Error != "" || parsed.AccessToken == "" {
		return "", fmt.Errorf("lark token error code=%d err=%s", parsed.Code, parsed.Error)
	}
	return parsed.AccessToken, nil
}

func (c *LarkConfig) fetchUserInfo(ctx context.Context, accessToken string) (*larkUserProfile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/open-apis/authen/v1/user_info", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("lark user_info HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			OpenID          string `json:"open_id"`
			UnionID         string `json:"union_id"`
			TenantKey       string `json:"tenant_key"`
			Name            string `json:"name"`
			EnName          string `json:"en_name"`
			Email           string `json:"email"`
			EnterpriseEmail string `json:"enterprise_email"`
			AvatarURL       string `json:"avatar_url"`
			AvatarThumb     string `json:"avatar_thumb"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("lark user_info decode failed: %w", err)
	}
	if parsed.Code != 0 || strings.TrimSpace(parsed.Data.OpenID) == "" {
		return nil, fmt.Errorf("lark user_info error code=%d msg=%s", parsed.Code, parsed.Msg)
	}

	email := normalizeEmail(parsed.Data.EnterpriseEmail)
	if email == "" {
		email = normalizeEmail(parsed.Data.Email)
	}
	name := strings.TrimSpace(parsed.Data.Name)
	if name == "" {
		name = strings.TrimSpace(parsed.Data.EnName)
	}
	if name == "" && email != "" {
		if idx := strings.Index(email, "@"); idx > 0 {
			name = email[:idx]
		}
	}
	if name == "" {
		name = "Lark 成员"
	}
	avatar := strings.TrimSpace(parsed.Data.AvatarURL)
	if avatar == "" {
		avatar = strings.TrimSpace(parsed.Data.AvatarThumb)
	}

	return &larkUserProfile{
		OpenID:    strings.TrimSpace(parsed.Data.OpenID),
		UnionID:   strings.TrimSpace(parsed.Data.UnionID),
		TenantKey: strings.TrimSpace(parsed.Data.TenantKey),
		Name:      truncateRunes(name, 40),
		Email:     email,
		AvatarURL: avatar,
	}, nil
}

func (srv *Server) handleLarkLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if srv.lark == nil || !srv.lark.Enabled() {
		http.Redirect(w, r, "/me?error=lark_not_configured", http.StatusFound)
		return
	}

	state := GenerateRawToken(24)
	verifier := GenerateRawToken(32)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	signedCookie := srv.auth.SignOAuthState(state, verifier, 5*time.Minute)
	http.SetCookie(w, &http.Cookie{
		Name:     larkOAuthStateCookie,
		Value:    signedCookie,
		Path:     "/api/auth/lark",
		MaxAge:   300,
		HttpOnly: true,
		Secure:   IsRequestHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})

	q := url.Values{}
	q.Set("client_id", srv.lark.AppID)
	q.Set("redirect_uri", srv.lark.RedirectURI())
	q.Set("response_type", "code")
	q.Set("scope", "contact:user.email:readonly")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")

	authURL := srv.lark.AuthURL + "/open-apis/authen/v1/authorize?" + q.Encode()
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (srv *Server) handleLarkCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	// Always clear one-time OAuth state cookie immediately.
	http.SetCookie(w, &http.Cookie{
		Name:     larkOAuthStateCookie,
		Value:    "",
		Path:     "/api/auth/lark",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   IsRequestHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})

	if srv.lark == nil || !srv.lark.Enabled() {
		http.Redirect(w, r, "/me?error=lark_not_configured", http.StatusFound)
		return
	}
	if strings.TrimSpace(r.URL.Query().Get("error")) != "" {
		http.Redirect(w, r, "/me?error=oauth_denied", http.StatusFound)
		return
	}

	code := strings.TrimSpace(r.URL.Query().Get("code"))
	gotState := strings.TrimSpace(r.URL.Query().Get("state"))
	stateCookie, err := r.Cookie(larkOAuthStateCookie)
	if err != nil || code == "" || gotState == "" {
		http.Redirect(w, r, "/me?error=invalid_state", http.StatusFound)
		return
	}
	statePayload, ok := srv.auth.VerifyOAuthState(stateCookie.Value)
	if !ok || subtle.ConstantTimeCompare([]byte(gotState), []byte(statePayload.State)) != 1 {
		http.Redirect(w, r, "/me?error=invalid_state", http.StatusFound)
		return
	}

	accessToken, err := srv.lark.exchangeCode(r.Context(), code, statePayload.Verifier)
	if err != nil {
		log.Printf("lark oauth token exchange failed: %v", err)
		http.Redirect(w, r, "/me?error=token_exchange_failed", http.StatusFound)
		return
	}
	profile, err := srv.lark.fetchUserInfo(r.Context(), accessToken)
	if err != nil {
		log.Printf("lark oauth user_info failed: %v", err)
		http.Redirect(w, r, "/me?error=userinfo_failed", http.StatusFound)
		return
	}

	clientIP := ClientIPFromRequest(r)

	// Mandatory tenant lock: reject any Lark user outside our company tenant.
	if profile.TenantKey == "" || subtle.ConstantTimeCompare([]byte(profile.TenantKey), []byte(srv.lark.TenantKey)) != 1 {
		_ = srv.store.InsertMemberAudit("system", "lark_oauth", "lark_tenant_rejected", "", map[string]any{
			"gotTenant": profile.TenantKey,
			"email":     profile.Email,
		}, clientIP)
		http.Redirect(w, r, "/me?error=tenant_mismatch", http.StatusFound)
		return
	}

	defaultRole := strings.TrimSpace(srv.store.GetSetting("default_member_role"))
	if defaultRole == "" {
		defaultRole = "member_basic"
	}
	defaultRoleRestricted, _ := srv.proxySync.RoleHasRestricted(r.Context(), defaultRole, false)

	member, needsSync, needsProxySync, err := srv.store.UpsertMemberFromLark(profile, srv.lark.IsEmailDomainAllowed, defaultRoleRestricted, clientIP)
	if err != nil {
		switch {
		case errors.Is(err, errMemberDisabled):
			http.Redirect(w, r, "/me?error=disabled", http.StatusFound)
		case errors.Is(err, errAutoProvisionDisabled):
			http.Redirect(w, r, "/me?error=not_provisioned", http.StatusFound)
		default:
			log.Printf("lark member upsert failed: %v", err)
			http.Redirect(w, r, "/me?error=server_error", http.StatusFound)
		}
		return
	}

	if needsProxySync {
		srv.proxySync.MarkChanged(false)
	}
	// Sync Worker AFTER SQLite transaction commits (never hold SQLite writer lock during HTTP).
	if needsSync && srv.subSync != nil && srv.subSync.Enabled() {
		_ = srv.subSync.TriggerAndWait(r.Context(), 1500*time.Millisecond)
	}

	sessTok, _ := srv.auth.SignMemberToken(member.id, member.sessionVersion, memberSessionTTL)
	http.SetCookie(w, &http.Cookie{
		Name:     memberSessionCookie,
		Value:    sessTok,
		Path:     "/",
		MaxAge:   int(memberSessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   IsRequestHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/me", http.StatusFound)
}
