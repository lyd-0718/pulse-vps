package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	errMemberDisabled        = errors.New("member disabled")
	errAutoProvisionDisabled = errors.New("auto provision disabled")
	reSubToken               = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
)

type memberRow struct {
	id                string
	kind              string
	larkOpenID        string
	larkUnionID       string
	larkTenantKey     string
	name              string
	email             string
	avatarURL         string
	status            string
	roleID            string
	subToken          string
	subTokenRotatedAt int64
	sessionVersion    int
	proxyUser         string
	proxyPassStd      string
	proxyPassRes      string
	legacyProfileID   string
	lastLoginAt       int64
	createdAt         int64
	updatedAt         int64
	notes             string
	quotaGb           float64
}

const memberSelectCols = `
	id, kind, COALESCE(lark_open_id,''), COALESCE(lark_union_id,''), COALESCE(lark_tenant_key,''),
	name, COALESCE(email,''), COALESCE(avatar_url,''), status, role_id,
	sub_token, COALESCE(sub_token_rotated_at,0), COALESCE(session_version,1),
	COALESCE(proxy_user,''), COALESCE(proxy_pass_std,''), COALESCE(proxy_pass_res,''),
	COALESCE(legacy_profile_id,''), COALESCE(last_login_at,0), created_at, updated_at, COALESCE(notes,''),
	COALESCE(quota_gb,-1)`

func scanMemberRow(scanner interface{ Scan(dest ...any) error }) (memberRow, error) {
	var r memberRow
	err := scanner.Scan(
		&r.id, &r.kind, &r.larkOpenID, &r.larkUnionID, &r.larkTenantKey,
		&r.name, &r.email, &r.avatarURL, &r.status, &r.roleID,
		&r.subToken, &r.subTokenRotatedAt, &r.sessionVersion,
		&r.proxyUser, &r.proxyPassStd, &r.proxyPassRes,
		&r.legacyProfileID, &r.lastLoginAt, &r.createdAt, &r.updatedAt, &r.notes,
		&r.quotaGb,
	)
	return r, err
}

func makeSubTokenHint(tok string) string {
	if len(tok) >= 10 {
		return tok[:4] + "…" + tok[len(tok)-4:]
	}
	if len(tok) > 4 {
		return tok[:4] + "…"
	}
	return tok
}

func mapMemberRow(r memberRow, includeToken bool) MemberDto {
	dto := MemberDto{
		ID:                r.id,
		Kind:              r.kind,
		LarkOpenID:        r.larkOpenID,
		LarkBound:         r.larkOpenID != "",
		Name:              r.name,
		Email:             r.email,
		AvatarURL:         r.avatarURL,
		Status:            r.status,
		RoleID:            r.roleID,
		SubTokenHint:      makeSubTokenHint(r.subToken),
		SubTokenRotatedAt: r.subTokenRotatedAt,
		ProxyUser:         r.proxyUser,
		HasProxyPassStd:   r.proxyPassStd != "",
		HasProxyPassRes:   r.proxyPassRes != "",
		LegacyProfileID:   r.legacyProfileID,
		LastLoginAt:       r.lastLoginAt,
		CreatedAt:         r.createdAt,
		UpdatedAt:         r.updatedAt,
		Notes:             r.notes,
		QuotaGb:           r.quotaGb,
	}
	if includeToken {
		dto.SubToken = r.subToken
	}
	return dto
}

func normalizeEmail(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func nullIfEmpty(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return s
}

func normalizeMemberKind(k string) (string, bool) {
	switch strings.TrimSpace(k) {
	case "", "human":
		return "human", true
	case "device":
		return "device", true
	default:
		return "", false
	}
}

func normalizeMemberStatus(st string) (string, bool) {
	switch strings.TrimSpace(st) {
	case "", "active":
		return "active", true
	case "disabled":
		return "disabled", true
	default:
		return "", false
	}
}

func (s *Store) ListMembersRaw() ([]memberRow, error) {
	rows, err := s.db.Query("SELECT " + memberSelectCols + " FROM members ORDER BY CASE status WHEN 'active' THEN 0 ELSE 1 END, kind ASC, created_at ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]memberRow, 0)
	for rows.Next() {
		r, err := scanMemberRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Store) GetMemberByID(id string) (*memberRow, error) {
	row := s.db.QueryRow("SELECT "+memberSelectCols+" FROM members WHERE id = ?", id)
	r, err := scanMemberRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) CountMembers() (int, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM members").Scan(&n)
	return n, err
}

func insertAuditTx(tx *sql.Tx, actorType, actorID, action, targetMemberID string, detail map[string]any, ip string, now int64) error {
	detailStr := "{}"
	if len(detail) > 0 {
		if b, err := json.Marshal(detail); err == nil {
			detailStr = string(b)
		}
	}
	_, err := tx.Exec(
		`INSERT INTO member_audit_logs (actor_type, actor_id, action, target_member_id, detail_json, ip, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		actorType, actorID, action, targetMemberID, detailStr, ip, now,
	)
	return err
}

func (s *Store) InsertMemberAudit(actorType, actorID, action, targetMemberID string, detail map[string]any, ip string) error {
	detailStr := "{}"
	if len(detail) > 0 {
		if b, err := json.Marshal(detail); err == nil {
			detailStr = string(b)
		}
	}
	_, err := s.db.Exec(
		`INSERT INTO member_audit_logs (actor_type, actor_id, action, target_member_id, detail_json, ip, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		actorType, actorID, action, targetMemberID, detailStr, ip, time.Now().UnixMilli(),
	)
	return err
}

func (s *Store) ListMemberAuditLogs(memberID string, limit int) ([]MemberAuditDto, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	var (
		rows *sql.Rows
		err  error
	)
	if strings.TrimSpace(memberID) != "" {
		rows, err = s.db.Query(
			`SELECT id, actor_type, actor_id, action, COALESCE(target_member_id,''), COALESCE(detail_json,'{}'), COALESCE(ip,''), created_at
			 FROM member_audit_logs WHERE target_member_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`,
			memberID, limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT id, actor_type, actor_id, action, COALESCE(target_member_id,''), COALESCE(detail_json,'{}'), COALESCE(ip,''), created_at
			 FROM member_audit_logs ORDER BY created_at DESC, id DESC LIMIT ?`,
			limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MemberAuditDto, 0)
	for rows.Next() {
		var item MemberAuditDto
		if err := rows.Scan(&item.ID, &item.ActorType, &item.ActorID, &item.Action, &item.TargetMemberID, &item.DetailJSON, &item.IP, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

// UpsertMemberFromLark executes the short SQLite transaction for Lark OAuth login:
//  1. Match by lark_open_id
//  2. Otherwise, if email is non-empty AND passes domain allowlist, auto-claim a pre-imported
//     human non-admin_full row with lark_open_id IS NULL (cannot hijack devices or admin_full)
//  3. Otherwise, if lark_auto_provision == '1', auto-provision a new member on default_member_role.
func (s *Store) UpsertMemberFromLark(profile *larkUserProfile, emailDomainAllowed func(string) bool, defaultRoleRestricted bool, ip string) (*memberRow, bool, bool, error) {
	now := time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, false, false, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	// 1. Lookup by lark_open_id
	existing, err := scanMemberRow(tx.QueryRow("SELECT "+memberSelectCols+" FROM members WHERE lark_open_id = ?", profile.OpenID))
	if err == nil {
		if existing.status != "active" {
			_ = insertAuditTx(tx, "member", existing.id, "lark_login_disabled", existing.id, map[string]any{"email": profile.Email}, ip, now)
			if err := tx.Commit(); err != nil {
				return nil, false, false, err
			}
			tx = nil
			return nil, false, false, errMemberDisabled
		}
		nextName := existing.name
		if profile.Name != "" {
			nextName = profile.Name
		}
		nextEmail := existing.email
		if profile.Email != "" && profile.Email != existing.email {
			// Only update email if it does not collide with another member.
			var otherID string
			if err := tx.QueryRow("SELECT id FROM members WHERE email = ? AND id != ?", profile.Email, existing.id).Scan(&otherID); err == sql.ErrNoRows {
				nextEmail = profile.Email
			}
		}
		needsSync := nextName != existing.name || nextEmail != existing.email
		_, err = tx.Exec(
			`UPDATE members SET name=?, email=?, avatar_url=?, lark_union_id=?, lark_tenant_key=?, last_login_at=?, updated_at=? WHERE id=?`,
			nextName, nullIfEmpty(nextEmail), profile.AvatarURL, profile.UnionID, profile.TenantKey, now, now, existing.id,
		)
		if err != nil {
			return nil, false, false, err
		}
		if needsSync {
			_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('sub_sync_dirty', '1')")
		}
		_ = insertAuditTx(tx, "member", existing.id, "lark_login", existing.id, map[string]any{"email": nextEmail}, ip, now)
		if err := tx.Commit(); err != nil {
			return nil, false, false, err
		}
		tx = nil
		existing.name = nextName
		existing.email = nextEmail
		existing.avatarURL = profile.AvatarURL
		existing.lastLoginAt = now
		existing.updatedAt = now
		return &existing, needsSync, false, nil
	}
	if err != sql.ErrNoRows {
		return nil, false, false, err
	}

	// 2. Safe legacy email claim: ONLY non-empty allowed-domain email, human, non-admin_full, unbound.
	if profile.Email != "" && emailDomainAllowed != nil && emailDomainAllowed(profile.Email) {
		claimed, claimErr := scanMemberRow(tx.QueryRow(
			`SELECT `+memberSelectCols+` FROM members
			 WHERE kind = 'human' AND role_id != 'admin_full' AND lark_open_id IS NULL AND email = ?`,
			profile.Email,
		))
		if claimErr == nil {
			if claimed.status != "active" {
				_ = insertAuditTx(tx, "member", claimed.id, "lark_login_disabled", claimed.id, map[string]any{"email": profile.Email, "reason": "legacy_disabled"}, ip, now)
				if err := tx.Commit(); err != nil {
					return nil, false, false, err
				}
				tx = nil
				return nil, false, false, errMemberDisabled
			}
			nextName := claimed.name
			if profile.Name != "" {
				nextName = profile.Name
			}
			_, err = tx.Exec(
				`UPDATE members SET lark_open_id=?, lark_union_id=?, lark_tenant_key=?, name=?, avatar_url=?, last_login_at=?, updated_at=? WHERE id=?`,
				profile.OpenID, profile.UnionID, profile.TenantKey, nextName, profile.AvatarURL, now, now, claimed.id,
			)
			if err != nil {
				return nil, false, false, err
			}
			needsSync := nextName != claimed.name
			if needsSync {
				_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('sub_sync_dirty', '1')")
			}
			_ = insertAuditTx(tx, "member", claimed.id, "legacy_bind", claimed.id, map[string]any{"email": profile.Email, "legacyProfileId": claimed.legacyProfileID}, ip, now)
			if err := tx.Commit(); err != nil {
				return nil, false, false, err
			}
			tx = nil
			claimed.larkOpenID = profile.OpenID
			claimed.larkUnionID = profile.UnionID
			claimed.larkTenantKey = profile.TenantKey
			claimed.name = nextName
			claimed.avatarURL = profile.AvatarURL
			claimed.lastLoginAt = now
			claimed.updatedAt = now
			return &claimed, needsSync, false, nil
		}
		if claimErr != sql.ErrNoRows {
			return nil, false, false, claimErr
		}
	}

	// 3. Auto-provision if enabled
	var autoProv string
	_ = tx.QueryRow("SELECT value FROM settings WHERE key = 'lark_auto_provision'").Scan(&autoProv)
	if autoProv != "1" {
		_ = insertAuditTx(tx, "system", "lark_oauth", "lark_provision_blocked", "", map[string]any{"email": profile.Email}, ip, now)
		if err := tx.Commit(); err != nil {
			return nil, false, false, err
		}
		tx = nil
		return nil, false, false, errAutoProvisionDisabled
	}

	var defaultRole string
	_ = tx.QueryRow("SELECT value FROM settings WHERE key = 'default_member_role'").Scan(&defaultRole)
	defaultRole = strings.TrimSpace(defaultRole)
	if defaultRole == "" {
		defaultRole = "member_basic"
	}

	// If email already belongs to an existing row (e.g. admin_full waiting for manual bind or a device),
	// refuse to silently create a duplicate email collision.
	emailToStore := profile.Email
	if emailToStore != "" {
		var clashID string
		if err := tx.QueryRow("SELECT id FROM members WHERE email = ?", emailToStore).Scan(&clashID); err == nil {
			// Email belongs to an existing protected account (e.g. admin_full) -> require admin to bind manually.
			_ = insertAuditTx(tx, "system", "lark_oauth", "lark_email_protected", clashID, map[string]any{"email": emailToStore}, ip, now)
			if err := tx.Commit(); err != nil {
				return nil, false, false, err
			}
			tx = nil
			return nil, false, false, errAutoProvisionDisabled
		}
	}

	id := GenerateID("mem")
	subToken := GenerateRawToken(24)
	proxyUser := GenerateProxyUser()
	proxyPassStd := GenerateRawToken(24)
	proxyPassRes := ""
	if defaultRoleRestricted {
		proxyPassRes = GenerateRawToken(24)
	}
	_, err = tx.Exec(
		`INSERT INTO members (
			id, kind, lark_open_id, lark_union_id, lark_tenant_key,
			name, email, avatar_url, status, role_id,
			sub_token, sub_token_rotated_at, session_version,
			proxy_user, proxy_pass_std, proxy_pass_res,
			last_login_at, created_at, updated_at, notes
		) VALUES (?, 'human', ?, ?, ?, ?, ?, ?, 'active', ?, ?, 0, 1, ?, ?, ?, ?, ?, ?, '')`,
		id, profile.OpenID, profile.UnionID, profile.TenantKey,
		profile.Name, nullIfEmpty(emailToStore), profile.AvatarURL, defaultRole,
		subToken, proxyUser, proxyPassStd, proxyPassRes, now, now, now,
	)
	if err != nil {
		return nil, false, false, err
	}
	_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('sub_sync_dirty', '1')")
	_ = insertAuditTx(tx, "member", id, "auto_claim", id, map[string]any{"email": emailToStore, "roleId": defaultRole}, ip, now)
	if err := tx.Commit(); err != nil {
		return nil, false, false, err
	}
	tx = nil
	return &memberRow{
		id:             id,
		kind:           "human",
		larkOpenID:     profile.OpenID,
		larkUnionID:    profile.UnionID,
		larkTenantKey:  profile.TenantKey,
		name:           profile.Name,
		email:          emailToStore,
		avatarURL:      profile.AvatarURL,
		status:         "active",
		roleID:         defaultRole,
		subToken:       subToken,
		sessionVersion: 1,
		proxyUser:      proxyUser,
		proxyPassStd:   proxyPassStd,
		proxyPassRes:   proxyPassRes,
		lastLoginAt:    now,
		createdAt:      now,
		updatedAt:      now,
		quotaGb:        -1,
	}, true, true, nil
}

func (srv *Server) expectedPublicOrigin(r *http.Request) string {
	if srv.lark != nil && srv.lark.PublicOrigin != "" {
		return srv.lark.PublicOrigin
	}
	scheme := "http"
	if IsRequestHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// checkMemberCSRF enforces JSON content-type AND strict same-origin proof for cookie-authenticated POST routes.
// Crucially, it rejects "same-site" (sibling subdomain) requests as well as cross-site requests.
func (srv *Server) checkMemberCSRF(r *http.Request) bool {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if !strings.HasPrefix(ct, "application/json") {
		return false
	}
	sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if sfs != "" && sfs != "same-origin" {
		return false
	}
	origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
	expected := srv.expectedPublicOrigin(r)
	if origin != "" {
		return strings.EqualFold(origin, expected)
	}
	return sfs == "same-origin"
}

func (srv *Server) authenticateMember(r *http.Request) (*memberRow, bool) {
	cookie, err := r.Cookie(memberSessionCookie)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return nil, false
	}
	payload, ok := srv.auth.VerifyMemberToken(cookie.Value)
	if !ok {
		return nil, false
	}
	member, err := srv.store.GetMemberByID(payload.Mid)
	if err != nil || member == nil {
		return nil, false
	}
	if member.status != "active" || member.sessionVersion != payload.SV {
		return nil, false
	}
	return member, true
}

func (srv *Server) buildSubSyncStatus() SubSyncStatusDto {
	lastAt, _ := strconv.ParseInt(srv.store.GetSetting("sub_sync_last_at"), 10, 64)
	defRole := strings.TrimSpace(srv.store.GetSetting("default_member_role"))
	if defRole == "" {
		defRole = "member_basic"
	}
	now := time.Now()
	return SubSyncStatusDto{
		Configured:      srv.subSync != nil && srv.subSync.Enabled(),
		WorkerURL:       srv.subSync.WorkerURL(),
		WorkerManaged:   srv.subSync.CachedWorkerManaged(),
		Dirty:           srv.store.GetSetting("sub_sync_dirty") == "1",
		Hash:            srv.store.GetSetting("sub_sync_hash"),
		LastSyncedAt:    lastAt,
		LastError:       srv.store.GetSetting("sub_sync_last_err"),
		LarkEnabled:     srv.lark != nil && srv.lark.Enabled(),
		AutoProvision:   srv.store.GetSetting("lark_auto_provision") == "1",
		DefaultRoleID:   defRole,
		AllowedDomains:  srv.lark.AllowedDomainsString(),
		DefaultQuotaGb:  srv.store.DefaultMemberQuotaGB(),
		QuotaEnforce:    srv.store.QuotaEnforceEnabled(),
		TrafficCycleKey: trafficCycleKey(now),
		NextResetAt:     nextTrafficResetUnix(now),
	}
}

func (srv *Server) registerMemberRoutes(mux *http.ServeMux) {
	// --- Lark OAuth routes ---
	mux.HandleFunc("GET /api/auth/lark/login", srv.handleLarkLogin)
	mux.HandleFunc("GET /api/auth/lark/callback", srv.handleLarkCallback)

	// --- Employee self-service routes (/me) ---
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		siteTitle := srv.store.GetSetting("site_title")
		if siteTitle == "" {
			siteTitle = "Prism"
		}
		member, ok := srv.authenticateMember(r)
		if !ok {
			if _, err := r.Cookie(memberSessionCookie); err == nil {
				http.SetCookie(w, &http.Cookie{
					Name:     memberSessionCookie,
					Value:    "",
					Path:     "/",
					MaxAge:   -1,
					HttpOnly: true,
					Secure:   IsRequestHTTPS(r),
					SameSite: http.SameSiteLaxMode,
				})
			}
			writeJSON(w, http.StatusOK, MeResponse{
				Authenticated: false,
				LarkEnabled:   srv.lark != nil && srv.lark.Enabled(),
				SiteTitle:     siteTitle,
			})
			return
		}

		var roleInfo *SubRoleDto
		if srv.subSync != nil && srv.subSync.Enabled() {
			if roles, _, err := srv.subSync.FetchRoles(r.Context(), false); err == nil {
				for i := range roles {
					if roles[i].ID == member.roleID {
						cp := roles[i]
						roleInfo = &cp
						break
					}
				}
			}
		}

		nowTime := time.Now()
		now := nowTime.UnixMilli()
		syncNotice := (now-member.createdAt < 60_000) || (member.subTokenRotatedAt > 0 && now-member.subTokenRotatedAt < 60_000)
		dto := mapMemberRow(*member, true)
		if tr, err := srv.store.LoadMemberTrafficDto(*member, nowTime); err == nil {
			dto.Traffic = tr
		}
		writeJSON(w, http.StatusOK, MeResponse{
			Authenticated: true,
			LarkEnabled:   srv.lark != nil && srv.lark.Enabled(),
			SubWorkerURL:  srv.subSync.WorkerURL(),
			Member:        &dto,
			Role:          roleInfo,
			SyncNotice:    syncNotice,
			SiteTitle:     siteTitle,
		})
	})

	mux.HandleFunc("POST /api/me/rotate-token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !srv.checkMemberCSRF(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "拒绝跨站请求"})
			return
		}
		member, ok := srv.authenticateMember(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "登录已过期，请重新登录"})
			return
		}
		if !srv.auth.AllowMemberRotate(member.id) {
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "重置过于频繁，每小时最多重置 3 次"})
			return
		}

		now := time.Now().UnixMilli()
		newToken := GenerateRawToken(24)
		nextUser := strings.TrimSpace(member.proxyUser)
		if nextUser == "" {
			nextUser = GenerateProxyUser()
		}
		nextStd := GenerateRawToken(24)
		wantRes, known := srv.proxySync.RoleHasRestricted(r.Context(), member.roleID, false)
		nextRes := ""
		if wantRes || (!known && member.proxyPassRes != "") {
			nextRes = GenerateRawToken(24)
		}

		tx, err := srv.store.db.Begin()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_, err = tx.Exec(
			`UPDATE members SET sub_token=?, sub_token_rotated_at=?, proxy_user=?, proxy_pass_std=?, proxy_pass_res=?, updated_at=? WHERE id=?`,
			newToken, now, nextUser, nextStd, nextRes, now, member.id,
		)
		if err != nil {
			_ = tx.Rollback()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('sub_sync_dirty', '1')")
		_ = insertAuditTx(tx, "member", member.id, "rotate_token", member.id, map[string]any{"self": true}, ClientIPFromRequest(r), now)
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		srv.proxySync.MarkChanged(true)
		if srv.subSync != nil && srv.subSync.Enabled() {
			_ = srv.subSync.TriggerAndWait(r.Context(), 1500*time.Millisecond)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                true,
			"subToken":          newToken,
			"subTokenHint":      makeSubTokenHint(newToken),
			"subTokenRotatedAt": now,
			"syncNotice":        true,
		})
	})

	mux.HandleFunc("POST /api/me/logout", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !srv.checkMemberCSRF(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "拒绝跨站请求"})
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     memberSessionCookie,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   IsRequestHTTPS(r),
			SameSite: http.SameSiteLaxMode,
		})
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	// --- Admin team & subscription routes ---
	mux.HandleFunc("GET /api/members", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		raw, err := srv.store.ListMembersRaw()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		nowTime := time.Now()
		cycleKey := trafficCycleKey(nowTime)
		resetAt := nextTrafficResetUnix(nowTime)
		defaultQuotaGB := srv.store.DefaultMemberQuotaGB()
		enforceQuota := srv.store.QuotaEnforceEnabled()
		trafficMap, _ := srv.store.LoadCycleTrafficMap(cycleKey)

		members := make([]MemberDto, 0, len(raw))
		for _, m := range raw {
			dto := mapMemberRow(m, true)
			dto.Traffic = buildMemberTrafficDto(m.quotaGb, trafficMap[m.id], cycleKey, resetAt, defaultQuotaGB, enforceQuota)
			members = append(members, dto)
		}
		roles := []SubRoleDto{}
		if srv.subSync != nil && srv.subSync.Enabled() {
			force := r.URL.Query().Get("refresh") == "1"
			if fetched, _, err := srv.subSync.FetchRoles(r.Context(), force); err == nil || len(fetched) > 0 {
				roles = fetched
			}
		}
		writeJSON(w, http.StatusOK, MembersListResponse{
			Members: members,
			Roles:   roles,
			Sync:    srv.buildSubSyncStatus(),
		})
	})

	mux.HandleFunc("POST /api/members", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		var body MemberUpsertPayload
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式有误"})
			return
		}
		name := ""
		if body.Name != nil {
			name = truncateRunes(*body.Name, 40)
		}
		if name == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "名称不能为空"})
			return
		}
		kindRaw := "human"
		if body.Kind != nil {
			kindRaw = *body.Kind
		}
		kind, ok := normalizeMemberKind(kindRaw)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "类型必须是 human 或 device"})
			return
		}
		statusRaw := "active"
		if body.Status != nil {
			statusRaw = *body.Status
		}
		status, ok := normalizeMemberStatus(statusRaw)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "状态必须是 active 或 disabled"})
			return
		}
		roleID := strings.TrimSpace(srv.store.GetSetting("default_member_role"))
		if body.RoleID != nil && strings.TrimSpace(*body.RoleID) != "" {
			roleID = strings.TrimSpace(*body.RoleID)
		}
		if roleID == "" {
			roleID = "member_basic"
		}
		email := ""
		if body.Email != nil {
			email = normalizeEmail(*body.Email)
		}
		notes := ""
		if body.Notes != nil {
			notes = truncateRunes(*body.Notes, 200)
		}
		quotaGb := -1.0
		if body.QuotaGb != nil {
			q, ok := validateMemberQuotaGB(*body.QuotaGb)
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "流量配额需为 -1（默认）、0（不限）或 1 ~ 100000 GB"})
				return
			}
			quotaGb = q
		}

		id := GenerateID("mem")
		subToken := GenerateRawToken(24)
		proxyUser := GenerateProxyUser()
		proxyPassStd := GenerateRawToken(24)
		wantRes, _ := srv.proxySync.RoleHasRestricted(r.Context(), roleID, false)
		proxyPassRes := ""
		if wantRes {
			proxyPassRes = GenerateRawToken(24)
		}
		now := time.Now().UnixMilli()

		tx, err := srv.store.db.Begin()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_, err = tx.Exec(
			`INSERT INTO members (
				id, kind, name, email, status, role_id, sub_token, sub_token_rotated_at, session_version,
				proxy_user, proxy_pass_std, proxy_pass_res,
				last_login_at, created_at, updated_at, notes, quota_gb
			) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 1, ?, ?, ?, 0, ?, ?, ?, ?)`,
			id, kind, name, nullIfEmpty(email), status, roleID, subToken, proxyUser, proxyPassStd, proxyPassRes, now, now, notes, quotaGb,
		)
		if err != nil {
			_ = tx.Rollback()
			errLow := strings.ToLower(err.Error())
			if strings.Contains(errLow, "unique") && strings.Contains(errLow, "email") {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "该邮箱已存在"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('sub_sync_dirty', '1')")
		_ = insertAuditTx(tx, "admin", "admin", "member_create", id, map[string]any{"name": name, "kind": kind, "roleId": roleID, "email": email, "quotaGb": quotaGb}, ClientIPFromRequest(r), now)
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		if status == "active" {
			srv.proxySync.MarkChanged(true)
		}
		if srv.subSync != nil && srv.subSync.Enabled() {
			_ = srv.subSync.TriggerAndWait(r.Context(), 1500*time.Millisecond)
		}
		created, _ := srv.store.GetMemberByID(id)
		var dto *MemberDto
		if created != nil {
			d := mapMemberRow(*created, true)
			if tr, err := srv.store.LoadMemberTrafficDto(*created, time.Now()); err == nil {
				d.Traffic = tr
			}
			dto = &d
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"member": dto,
			"sync":   srv.buildSubSyncStatus(),
		})
	})

	mux.HandleFunc("PUT /api/members/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		id := r.PathValue("id")
		existing, err := srv.store.GetMemberByID(id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if existing == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "成员不存在"})
			return
		}

		var body MemberUpsertPayload
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式有误"})
			return
		}

		name := existing.name
		if body.Name != nil && truncateRunes(*body.Name, 40) != "" {
			name = truncateRunes(*body.Name, 40)
		}
		kind := existing.kind
		if body.Kind != nil {
			k, ok := normalizeMemberKind(*body.Kind)
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "类型必须是 human 或 device"})
				return
			}
			kind = k
		}
		email := existing.email
		if body.Email != nil {
			email = normalizeEmail(*body.Email)
		}
		roleID := existing.roleID
		if body.RoleID != nil && strings.TrimSpace(*body.RoleID) != "" {
			roleID = strings.TrimSpace(*body.RoleID)
		}
		status := existing.status
		if body.Status != nil {
			st, ok := normalizeMemberStatus(*body.Status)
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "状态必须是 active 或 disabled"})
				return
			}
			status = st
		}
		notes := existing.notes
		if body.Notes != nil {
			notes = truncateRunes(*body.Notes, 200)
		}
		quotaGb := existing.quotaGb
		if body.QuotaGb != nil {
			q, ok := validateMemberQuotaGB(*body.QuotaGb)
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "流量配额需为 -1（默认）、0（不限）或 1 ~ 100000 GB"})
				return
			}
			quotaGb = q
		}
		quotaChanged := quotaGb != existing.quotaGb

		nextSV := existing.sessionVersion
		action := "member_update"
		detail := map[string]any{}
		if status != existing.status {
			if status == "disabled" {
				nextSV++
				action = "disable"
			} else {
				action = "enable"
			}
			detail["fromStatus"] = existing.status
			detail["toStatus"] = status
		} else if roleID != existing.roleID {
			action = "role_change"
			detail["fromRole"] = existing.roleID
			detail["toRole"] = roleID
		} else if quotaChanged {
			action = "quota_change"
		}
		if quotaChanged {
			detail["fromQuotaGb"] = existing.quotaGb
			detail["toQuotaGb"] = quotaGb
		}

		nextProxyUser := strings.TrimSpace(existing.proxyUser)
		if nextProxyUser == "" {
			nextProxyUser = GenerateProxyUser()
		}
		nextStd := strings.TrimSpace(existing.proxyPassStd)
		if nextStd == "" {
			nextStd = GenerateRawToken(24)
		}
		nextRes := strings.TrimSpace(existing.proxyPassRes)
		wantRes, knownRes := srv.proxySync.RoleHasRestricted(r.Context(), roleID, false)
		if wantRes {
			if nextRes == "" {
				nextRes = GenerateRawToken(24)
			}
		} else if knownRes && nextRes != "" {
			nextRes = ""
		}

		proxyChanged := status != existing.status || nextProxyUser != existing.proxyUser || nextStd != existing.proxyPassStd || nextRes != existing.proxyPassRes || (quotaChanged && srv.store.QuotaEnforceEnabled())

		now := time.Now().UnixMilli()
		tx, err := srv.store.db.Begin()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_, err = tx.Exec(
			`UPDATE members SET kind=?, name=?, email=?, status=?, role_id=?, session_version=?, proxy_user=?, proxy_pass_std=?, proxy_pass_res=?, notes=?, quota_gb=?, updated_at=? WHERE id=?`,
			kind, name, nullIfEmpty(email), status, roleID, nextSV, nextProxyUser, nextStd, nextRes, notes, quotaGb, now, id,
		)
		if err != nil {
			_ = tx.Rollback()
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "该邮箱已被其他成员使用"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('sub_sync_dirty', '1')")
		_ = insertAuditTx(tx, "admin", "admin", action, id, detail, ClientIPFromRequest(r), now)
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		if proxyChanged {
			srv.proxySync.MarkChanged(true)
		}
		if srv.subSync != nil && srv.subSync.Enabled() {
			_ = srv.subSync.TriggerAndWait(r.Context(), 1500*time.Millisecond)
		}
		updated, _ := srv.store.GetMemberByID(id)
		var dto *MemberDto
		if updated != nil {
			d := mapMemberRow(*updated, true)
			if tr, err := srv.store.LoadMemberTrafficDto(*updated, time.Now()); err == nil {
				d.Traffic = tr
			}
			dto = &d
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"member": dto,
			"sync":   srv.buildSubSyncStatus(),
		})
	})

	mux.HandleFunc("DELETE /api/members/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		id := r.PathValue("id")
		existing, err := srv.store.GetMemberByID(id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if existing == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "成员不存在"})
			return
		}

		now := time.Now().UnixMilli()
		tx, err := srv.store.db.Begin()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if _, err = tx.Exec("DELETE FROM member_traffic_monthly WHERE member_id = ?", id); err != nil {
			_ = tx.Rollback()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if _, err = tx.Exec("DELETE FROM member_traffic_daily WHERE member_id = ?", id); err != nil {
			_ = tx.Rollback()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_, err = tx.Exec("DELETE FROM members WHERE id = ?", id)
		if err != nil {
			_ = tx.Rollback()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('sub_sync_dirty', '1')")
		_ = insertAuditTx(tx, "admin", "admin", "member_delete", id, map[string]any{"name": existing.name, "email": existing.email}, ClientIPFromRequest(r), now)
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		srv.proxySync.MarkChanged(true)
		if srv.subSync != nil && srv.subSync.Enabled() {
			remain, _ := srv.store.CountMembers()
			if remain == 0 {
				_, _, _ = srv.subSync.SyncNow(r.Context(), nil, true)
			} else {
				_ = srv.subSync.TriggerAndWait(r.Context(), 1500*time.Millisecond)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"sync": srv.buildSubSyncStatus(),
		})
	})

	mux.HandleFunc("POST /api/members/{id}/rotate-token", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		id := r.PathValue("id")
		existing, err := srv.store.GetMemberByID(id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if existing == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "成员不存在"})
			return
		}

		now := time.Now().UnixMilli()
		newToken := GenerateRawToken(24)
		nextUser := strings.TrimSpace(existing.proxyUser)
		if nextUser == "" {
			nextUser = GenerateProxyUser()
		}
		nextStd := GenerateRawToken(24)
		wantRes, known := srv.proxySync.RoleHasRestricted(r.Context(), existing.roleID, false)
		nextRes := ""
		if wantRes || (!known && existing.proxyPassRes != "") {
			nextRes = GenerateRawToken(24)
		}

		tx, err := srv.store.db.Begin()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_, err = tx.Exec(
			`UPDATE members SET sub_token=?, sub_token_rotated_at=?, proxy_user=?, proxy_pass_std=?, proxy_pass_res=?, updated_at=? WHERE id=?`,
			newToken, now, nextUser, nextStd, nextRes, now, id,
		)
		if err != nil {
			_ = tx.Rollback()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('sub_sync_dirty', '1')")
		_ = insertAuditTx(tx, "admin", "admin", "rotate_token", id, map[string]any{"self": false}, ClientIPFromRequest(r), now)
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		srv.proxySync.MarkChanged(true)
		if srv.subSync != nil && srv.subSync.Enabled() {
			_ = srv.subSync.TriggerAndWait(r.Context(), 1500*time.Millisecond)
		}
		updated, _ := srv.store.GetMemberByID(id)
		var dto *MemberDto
		if updated != nil {
			d := mapMemberRow(*updated, true)
			if tr, err := srv.store.LoadMemberTrafficDto(*updated, time.Now()); err == nil {
				d.Traffic = tr
			}
			dto = &d
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"member": dto,
			"sync":   srv.buildSubSyncStatus(),
		})
	})

	mux.HandleFunc("POST /api/members/{id}/reset-traffic", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		id := r.PathValue("id")
		existing, err := srv.store.GetMemberByID(id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if existing == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "成员不存在"})
			return
		}

		nowTime := time.Now()
		prevTraffic, _ := srv.store.LoadMemberTrafficDto(*existing, nowTime)
		cycleKey, err := srv.store.ResetMemberCurrentMonthTraffic(id, nowTime)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_ = srv.store.UpdateSettings(map[string]string{"sub_sync_dirty": "1"})
		var prevUsed int64
		if prevTraffic != nil {
			prevUsed = prevTraffic.UsedBytes
		}
		_ = srv.store.InsertMemberAudit("admin", "admin", "quota_reset_usage", id, map[string]any{
			"cycleKey":      cycleKey,
			"prevUsedBytes": prevUsed,
		}, ClientIPFromRequest(r))

		if srv.proxySync != nil {
			srv.proxySync.MarkChanged(true)
		}
		if srv.subSync != nil && srv.subSync.Enabled() {
			_ = srv.subSync.TriggerAndWait(r.Context(), 1500*time.Millisecond)
		}
		dto := mapMemberRow(*existing, true)
		if tr, err := srv.store.LoadMemberTrafficDto(*existing, nowTime); err == nil {
			dto.Traffic = tr
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"cycleKey": cycleKey,
			"member":   &dto,
			"sync":     srv.buildSubSyncStatus(),
		})
	})

	mux.HandleFunc("GET /api/members/{id}/traffic", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		id := r.PathValue("id")
		existing, err := srv.store.GetMemberByID(id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if existing == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "成员不存在"})
			return
		}
		days, _ := strconv.Atoi(r.URL.Query().Get("days"))
		current, err := srv.store.LoadMemberTrafficDto(*existing, time.Now())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		monthly, daily, err := srv.store.LoadMemberTrafficHistory(id, days)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      id,
			"current": current,
			"monthly": monthly,
			"daily":   daily,
		})
	})

	mux.HandleFunc("GET /api/members/{id}/hits", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		id := r.PathValue("id")
		if srv.subSync == nil || !srv.subSync.Enabled() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "订阅 Worker 未配置"})
			return
		}
		hits, err := srv.subSync.FetchMemberHits(r.Context(), id)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "读取拉取记录失败: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "hits": hits})
	})

	mux.HandleFunc("GET /api/members/audit", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		memberID := strings.TrimSpace(r.URL.Query().Get("memberId"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		logs, err := srv.store.ListMemberAuditLogs(memberID, limit)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
	})

	mux.HandleFunc("PUT /api/members/settings", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		var body struct {
			AutoProvision  *bool    `json:"autoProvision"`
			DefaultRoleID  *string  `json:"defaultRoleId"`
			DefaultQuotaGb *float64 `json:"defaultQuotaGb"`
			QuotaEnforce   *bool    `json:"quotaEnforce"`
		}
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式有误"})
			return
		}
		updates := map[string]string{}
		quotaSettingChanged := false
		if body.AutoProvision != nil {
			updates["lark_auto_provision"] = boolToBit(*body.AutoProvision)
		}
		if body.DefaultRoleID != nil && strings.TrimSpace(*body.DefaultRoleID) != "" {
			updates["default_member_role"] = strings.TrimSpace(*body.DefaultRoleID)
		}
		if body.DefaultQuotaGb != nil {
			q, ok := validateDefaultQuotaGB(*body.DefaultQuotaGb)
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "默认月配额需为 0（不限）或 1 ~ 100000 GB"})
				return
			}
			updates["default_member_quota_gb"] = strconv.FormatFloat(q, 'f', -1, 64)
			updates["sub_sync_dirty"] = "1"
			quotaSettingChanged = true
		}
		if body.QuotaEnforce != nil {
			updates["quota_enforce_enabled"] = boolToBit(*body.QuotaEnforce)
			quotaSettingChanged = true
		}
		if err := srv.store.UpdateSettings(updates); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if quotaSettingChanged {
			if srv.proxySync != nil {
				srv.proxySync.MarkChanged(true)
			}
			if body.DefaultQuotaGb != nil && srv.subSync != nil && srv.subSync.Enabled() {
				_ = srv.subSync.TriggerAndWait(r.Context(), 1500*time.Millisecond)
			}
		}
		_ = srv.store.InsertMemberAudit("admin", "admin", "member_settings_update", "", map[string]any{
			"autoProvision":  srv.store.GetSetting("lark_auto_provision") == "1",
			"defaultRoleId":  srv.store.GetSetting("default_member_role"),
			"defaultQuotaGb": srv.store.DefaultMemberQuotaGB(),
			"quotaEnforce":   srv.store.QuotaEnforceEnabled(),
		}, ClientIPFromRequest(r))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sync": srv.buildSubSyncStatus()})
	})

	mux.HandleFunc("POST /api/members/sync-now", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		if srv.subSync == nil || !srv.subSync.Enabled() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "订阅 Worker 未配置 SUB_WORKER_URL / SUB_SYNC_TOKEN"})
			return
		}
		var body struct {
			AllowEmpty bool `json:"allowEmpty"`
		}
		_ = readJSON(r, &body)
		// Reconcile per-user residential creds against latest Worker role definitions before pushing.
		if srv.proxySync != nil {
			if changed, recErr := srv.proxySync.EnsureAllMembersProxyCreds(r.Context()); recErr == nil && changed > 0 {
				srv.proxySync.MarkChanged(true)
			}
		}
		hash, count, err := srv.subSync.SyncNow(r.Context(), nil, body.AllowEmpty)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"error": err.Error(),
				"sync":  srv.buildSubSyncStatus(),
			})
			return
		}
		_ = srv.store.InsertMemberAudit("admin", "admin", "sync_worker", "", map[string]any{"count": count, "hash": hash}, ClientIPFromRequest(r))
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"count": count,
			"hash":  hash,
			"sync":  srv.buildSubSyncStatus(),
		})
	})

	mux.HandleFunc("GET /api/members/legacy-preview", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		if srv.subSync == nil || !srv.subSync.Enabled() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "订阅 Worker 未配置"})
			return
		}
		profiles, managed, err := srv.subSync.FetchLegacyProfiles(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "拉取现网订阅列表失败: " + err.Error()})
			return
		}
		roles, _, err := srv.subSync.FetchRoles(r.Context(), true)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "拉取套餐模板失败: " + err.Error()})
			return
		}
		existing, _ := srv.store.ListMembersRaw()
		byToken := map[string]bool{}
		byLegacyID := map[string]bool{}
		for _, m := range existing {
			byToken[m.subToken] = true
			if m.legacyProfileID != "" {
				byLegacyID[m.legacyProfileID] = true
			}
		}
		for i := range profiles {
			if byToken[profiles[i].Token] || byLegacyID[profiles[i].ID] {
				profiles[i].AlreadyImported = true
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"profiles":      profiles,
			"roles":         roles,
			"workerManaged": managed,
		})
	})

	mux.HandleFunc("POST /api/members/import-legacy", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		if srv.subSync == nil || !srv.subSync.Enabled() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "订阅 Worker 未配置"})
			return
		}
		var body struct {
			Items []LegacyImportItem `json:"items"`
		}
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式有误"})
			return
		}
		legacyList, _, err := srv.subSync.FetchLegacyProfiles(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "读取现网订阅失败: " + err.Error()})
			return
		}
		roles, _, err := srv.subSync.FetchRoles(r.Context(), true)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "读取套餐模板失败: " + err.Error()})
			return
		}
		roleSet := map[string]bool{}
		roleRestricted := map[string]bool{}
		for _, rl := range roles {
			roleSet[rl.ID] = true
			roleRestricted[rl.ID] = rl.HasRestricted
		}

		existing, _ := srv.store.ListMembersRaw()
		existingTokens := map[string]bool{}
		existingLegacy := map[string]bool{}
		existingEmails := map[string]bool{}
		for _, m := range existing {
			existingTokens[m.subToken] = true
			if m.legacyProfileID != "" {
				existingLegacy[m.legacyProfileID] = true
			}
			if m.email != "" {
				existingEmails[normalizeEmail(m.email)] = true
			}
		}

		pendingLegacy := map[string]LegacyProfileDto{}
		for _, lp := range legacyList {
			if existingTokens[lp.Token] || existingLegacy[lp.ID] {
				continue
			}
			pendingLegacy[lp.ID] = lp
		}
		if len(pendingLegacy) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "imported": 0, "sync": srv.buildSubSyncStatus()})
			return
		}

		itemsByID := map[string]LegacyImportItem{}
		seenEmails := map[string]bool{}
		for _, item := range body.Items {
			lid := strings.TrimSpace(item.LegacyID)
			if lid == "" {
				continue
			}
			if _, ok := pendingLegacy[lid]; !ok {
				continue
			}
			if _, dup := itemsByID[lid]; dup {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "映射中存在重复的旧订阅 ID: " + lid})
				return
			}
			kind, ok := normalizeMemberKind(item.Kind)
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "类型必须是 human 或 device"})
				return
			}
			status, ok := normalizeMemberStatus(item.Status)
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "状态必须是 active 或 disabled"})
				return
			}
			roleID := strings.TrimSpace(item.RoleID)
			if roleID == "" || !roleSet[roleID] {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请为「" + item.Name + "」指定有效的套餐模板"})
				return
			}
			email := normalizeEmail(item.Email)
			if email != "" {
				if existingEmails[email] || seenEmails[email] {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "邮箱重复: " + email})
					return
				}
				seenEmails[email] = true
			}
			item.LegacyID = lid
			item.Kind = kind
			item.Status = status
			item.RoleID = roleID
			item.Email = email
			item.Name = truncateRunes(item.Name, 40)
			if item.Name == "" {
				item.Name = truncateRunes(pendingLegacy[lid].Name, 40)
			}
			itemsByID[lid] = item
		}

		// Completeness guard: refuse partial import so a subsequent full sync cannot accidentally drop unmapped live users.
		for lid, lp := range pendingLegacy {
			if _, ok := itemsByID[lid]; !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "为防漏同步导致现网用户断网，必须完成全部现网订阅映射（缺少：" + lp.Name + "）"})
				return
			}
		}

		now := time.Now().UnixMilli()
		tx, err := srv.store.db.Begin()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		migrateHits := map[string]string{}
		imported := 0
		for _, lp := range legacyList {
			item, ok := itemsByID[lp.ID]
			if !ok {
				continue
			}
			if !reSubToken.MatchString(lp.Token) {
				_ = tx.Rollback()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "旧订阅「" + lp.Name + "」的 Token 长度不合规范，请先在规则页核查"})
				return
			}
			newID := GenerateID("mem")
			proxyUser := GenerateProxyUser()
			proxyPassStd := GenerateRawToken(24)
			proxyPassRes := ""
			if roleRestricted[item.RoleID] {
				proxyPassRes = GenerateRawToken(24)
			}
			note := truncateRunes(item.Notes, 200)
			if note == "" {
				note = truncateRunes(lp.Note, 200)
			}
			_, err := tx.Exec(
				`INSERT INTO members (
					id, kind, name, email, status, role_id, sub_token, sub_token_rotated_at, session_version,
					proxy_user, proxy_pass_std, proxy_pass_res,
					legacy_profile_id, last_login_at, created_at, updated_at, notes
				) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 1, ?, ?, ?, ?, 0, ?, ?, ?)`,
				newID, item.Kind, item.Name, nullIfEmpty(item.Email), item.Status, item.RoleID,
				lp.Token, proxyUser, proxyPassStd, proxyPassRes, lp.ID, now, now, note,
			)
			if err != nil {
				_ = tx.Rollback()
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "导入「" + item.Name + "」失败: " + err.Error()})
				return
			}
			migrateHits[lp.ID] = newID
			imported++
		}
		_, _ = tx.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('sub_sync_dirty', '1')")
		_ = insertAuditTx(tx, "admin", "admin", "legacy_import", "", map[string]any{"imported": imported}, ClientIPFromRequest(r), now)
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		srv.proxySync.MarkChanged(false)
		// Sync immediately with migrateHits so hits:<oldId> -> hits:<newId> is preserved losslessly.
		_, _, syncErr := srv.subSync.SyncNow(r.Context(), migrateHits, false)
		resp := map[string]any{
			"ok":       true,
			"imported": imported,
			"sync":     srv.buildSubSyncStatus(),
		}
		if syncErr != nil {
			resp["syncWarning"] = "已导入到 Prism，但立即同步到 Worker 失败（将自动重试）: " + syncErr.Error()
		}
		writeJSON(w, http.StatusOK, resp)
	})

	// --- Embedded rules SSO session minting ---
	mux.HandleFunc("POST /api/sub/embed-session", func(w http.ResponseWriter, r *http.Request) {
		if !srv.isAdmin(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要管理员权限"})
			return
		}
		if srv.subSync == nil || !srv.subSync.Enabled() {
			writeJSON(w, http.StatusOK, EmbedSessionResponse{Configured: false})
			return
		}
		resp, err := srv.subSync.MintEmbedSSOURL()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, resp)
	})
}
