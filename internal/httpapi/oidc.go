package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/crypto"
	eoidc "github.com/jackzhoumg/easy-oncall/internal/oidc"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
	"golang.org/x/oauth2"
)

type oidcSettingsRequest struct {
	Enabled        bool     `json:"enabled"`
	Issuer         string   `json:"issuer"`
	ClientID       string   `json:"client_id"`
	ClientSecret   string   `json:"client_secret"`
	EmailClaim     string   `json:"email_claim"`
	UsernameClaim  string   `json:"username_claim"`
	PhoneClaim     string   `json:"phone_claim"`
	SubjectClaim   string   `json:"subject_claim"`
	Scopes         []string `json:"scopes"`
	AutoCreate     bool     `json:"auto_create"`
	ForceSSO       bool     `json:"force_sso"`
	SyncRoles      bool     `json:"sync_roles"`
	RoleClaim      string   `json:"role_claim"`
	DefaultRoles   []string `json:"default_roles"`
	SyncTeams      bool     `json:"sync_teams"`
	TeamClaim      string   `json:"team_claim"`
	DefaultTeamIDs []string `json:"default_team_ids"`
}

type oidcSettingsResponse struct {
	Enabled         bool     `json:"enabled"`
	Issuer          string   `json:"issuer"`
	ClientID        string   `json:"client_id"`
	ClientSecretSet bool     `json:"client_secret_set"`
	EmailClaim      string   `json:"email_claim"`
	UsernameClaim   string   `json:"username_claim"`
	PhoneClaim      string   `json:"phone_claim"`
	SubjectClaim    string   `json:"subject_claim"`
	Scopes          []string `json:"scopes"`
	AutoCreate      bool     `json:"auto_create"`
	ForceSSO        bool     `json:"force_sso"`
	SyncRoles       bool     `json:"sync_roles"`
	RoleClaim       string   `json:"role_claim"`
	DefaultRoles    []string `json:"default_roles"`
	SyncTeams       bool     `json:"sync_teams"`
	TeamClaim       string   `json:"team_claim"`
	DefaultTeamIDs  []string `json:"default_team_ids"`
	RedirectURL     string   `json:"redirect_url"`
}

// handleAuthMethods 告诉登录页当前可用的登录方式。未登录也可读，但不返回任何密钥。
func (s *Server) handleAuthMethods(w http.ResponseWriter, r *http.Request) {
	settings, err := s.queries.GetOIDCSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"password_login": true,
		"oidc_enabled":   settings.Enabled && settings.Issuer != "" && settings.ClientID != "",
		"force_sso":      settings.Enabled && settings.ForceSso,
	})
}

func (s *Server) handleGetOIDCSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.queries.GetOIDCSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, s.oidcSettingsResponse(r, settings))
}

func (s *Server) handlePutOIDCSettings(w http.ResponseWriter, r *http.Request) {
	var req oidcSettingsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	current, err := s.queries.GetOIDCSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	emailClaim := fallback(req.EmailClaim, "email")
	usernameClaim := fallback(req.UsernameClaim, "preferred_username")
	phoneClaim := fallback(req.PhoneClaim, "phone_number")
	subjectClaim := fallback(req.SubjectClaim, "sub")
	if err := eoidc.ValidateMatchFields(emailClaim, usernameClaim, phoneClaim); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_oidc")
		return
	}
	if req.Enabled && (strings.TrimSpace(req.Issuer) == "" || strings.TrimSpace(req.ClientID) == "") {
		writeError(w, http.StatusBadRequest, "invalid_oidc")
		return
	}
	secret := current.ClientSecretCiphertext
	if strings.TrimSpace(req.ClientSecret) != "" {
		ciphertext, _, err := crypto.Encrypt([]byte(s.cfg.MasterKey), req.ClientSecret)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		secret = ciphertext
	}
	if req.Enabled && len(secret) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_oidc")
		return
	}
	teamIDs, err := parseUUIDList(req.DefaultTeamIDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_oidc")
		return
	}
	scopes := req.Scopes
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email", "phone"}
	}
	saved, err := s.queries.UpsertOIDCSettings(r.Context(), sqlc.UpsertOIDCSettingsParams{
		Enabled:                req.Enabled,
		Issuer:                 strings.TrimSpace(req.Issuer),
		ClientID:               strings.TrimSpace(req.ClientID),
		ClientSecretCiphertext: secret,
		EmailClaim:             emailClaim,
		UsernameClaim:          usernameClaim,
		PhoneClaim:             phoneClaim,
		SubjectClaim:           subjectClaim,
		Scopes:                 scopes,
		AutoCreate:             req.AutoCreate,
		ForceSso:               req.ForceSSO,
		SyncRoles:              req.SyncRoles,
		RoleClaim:              fallback(req.RoleClaim, "roles"),
		DefaultRoles:           emptyIfNil(cleanNames(req.DefaultRoles)),
		SyncTeams:              req.SyncTeams,
		TeamClaim:              fallback(req.TeamClaim, "teams"),
		DefaultTeamIds:         teamIDs,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, s.oidcSettingsResponse(r, saved))
}

// handleOIDCStart 发起授权码 + PKCE 登录。state / nonce / verifier 存在服务端，浏览器只带走跳转。
func (s *Server) handleOIDCStart(w http.ResponseWriter, r *http.Request) {
	settings, oauthCfg, _, err := s.oidcClient(r)
	if err != nil || !settings.Enabled {
		http.Redirect(w, r, "/?oidc_error=oidc_disabled", http.StatusFound)
		return
	}
	state, err := randomHex(16)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	nonce, err := randomHex(16)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	verifier := oauth2.GenerateVerifier()
	_ = s.queries.DeleteExpiredOIDCLoginStates(r.Context())
	if err := s.queries.CreateOIDCLoginState(r.Context(), sqlc.CreateOIDCLoginStateParams{
		State:        state,
		Nonce:        nonce,
		CodeVerifier: verifier,
		RedirectUri:  oauthCfg.RedirectURL,
		ExpiresAt:    pgtype.Timestamptz{Time: time.Now().Add(10 * time.Minute), Valid: true},
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	http.Redirect(w, r, oauthCfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), gooidc.Nonce(nonce)), http.StatusFound)
}

// handleOIDCCallback 用授权码换 token，按 FlashDuty 规则关联或创建用户，再发本地会话。
func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	if errCode := r.URL.Query().Get("error"); errCode != "" {
		http.Redirect(w, r, "/?oidc_error=idp_denied", http.StatusFound)
		return
	}
	state := r.URL.Query().Get("state")
	code := r.URL.Query().Get("code")
	loginState, err := s.queries.GetOIDCLoginState(r.Context(), state)
	if err != nil || code == "" {
		http.Redirect(w, r, "/?oidc_error=invalid_state", http.StatusFound)
		return
	}
	_ = s.queries.DeleteOIDCLoginState(r.Context(), state)

	settings, oauthCfg, verifier, err := s.oidcClient(r)
	if err != nil || !settings.Enabled {
		http.Redirect(w, r, "/?oidc_error=oidc_disabled", http.StatusFound)
		return
	}
	oauthCfg.RedirectURL = loginState.RedirectUri
	token, err := oauthCfg.Exchange(r.Context(), code, oauth2.VerifierOption(loginState.CodeVerifier))
	if err != nil {
		http.Redirect(w, r, "/?oidc_error=token_exchange_failed", http.StatusFound)
		return
	}
	rawIDToken, _ := token.Extra("id_token").(string)
	idToken, err := verifier.Verify(r.Context(), rawIDToken)
	if err != nil || idToken.Nonce != loginState.Nonce {
		http.Redirect(w, r, "/?oidc_error=invalid_token", http.StatusFound)
		return
	}
	claims := map[string]any{}
	if err := idToken.Claims(&claims); err != nil {
		http.Redirect(w, r, "/?oidc_error=invalid_token", http.StatusFound)
		return
	}
	if settings.SyncRoles || settings.SyncTeams || missingMatchClaim(settings, claims) {
		if userInfo, infoErr := verifierProviderUserInfo(r.Context(), settings.Issuer, oauthCfg, token); infoErr == nil {
			for key, value := range userInfo {
				if _, exists := claims[key]; !exists {
					claims[key] = value
				}
			}
		}
	}

	user, created, err := s.resolveOIDCUser(r.Context(), settings, claims)
	if err != nil {
		http.Redirect(w, r, "/?oidc_error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	if err := s.syncOIDCAccess(r.Context(), settings, user, claims, created); err != nil {
		http.Redirect(w, r, "/?oidc_error=sync_failed", http.StatusFound)
		return
	}
	user, err = s.queries.GetUserByID(r.Context(), user.ID)
	if err != nil {
		http.Redirect(w, r, "/?oidc_error=internal_error", http.StatusFound)
		return
	}
	if err := s.issueSession(w, r, user); err != nil {
		http.Redirect(w, r, "/?oidc_error=internal_error", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) oidcClient(r *http.Request) (sqlc.OidcSetting, *oauth2.Config, *gooidc.IDTokenVerifier, error) {
	settings, err := s.queries.GetOIDCSettings(r.Context())
	if err != nil {
		return sqlc.OidcSetting{}, nil, nil, err
	}
	secret, err := crypto.Decrypt([]byte(s.cfg.MasterKey), settings.ClientSecretCiphertext)
	if err != nil {
		return settings, nil, nil, err
	}
	provider, err := gooidc.NewProvider(r.Context(), settings.Issuer)
	if err != nil {
		return settings, nil, nil, err
	}
	cfg := &oauth2.Config{
		ClientID:     settings.ClientID,
		ClientSecret: secret,
		RedirectURL:  requestOrigin(r) + "/api/v1/oidc/callback",
		Endpoint:     provider.Endpoint(),
		Scopes:       settings.Scopes,
	}
	return settings, cfg, provider.Verifier(&gooidc.Config{ClientID: settings.ClientID}), nil
}

func (s *Server) resolveOIDCUser(ctx context.Context, settings sqlc.OidcSetting, claims map[string]any) (sqlc.User, bool, error) {
	subject := eoidc.ClaimString(claims, settings.SubjectClaim)
	if settings.SubjectClaim != "" && subject == "" {
		return sqlc.User{}, false, errors.New("missing_subject")
	}
	if subject != "" {
		user, err := s.queries.GetUserByOIDCIdentity(ctx, sqlc.GetUserByOIDCIdentityParams{
			Issuer:  settings.Issuer,
			Subject: subject,
		})
		if err == nil {
			return user, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return sqlc.User{}, false, err
		}
	}

	matched, err := s.matchOIDCUser(ctx, settings, claims)
	if err != nil {
		return sqlc.User{}, false, err
	}
	created := false
	if matched.ID.Valid {
		if subject != "" {
			if err := s.queries.BindUserOIDCIdentity(ctx, sqlc.BindUserOIDCIdentityParams{
				Issuer:  settings.Issuer,
				Subject: subject,
				UserID:  matched.ID,
			}); err != nil {
				return sqlc.User{}, false, err
			}
		}
		_ = s.fillOIDCProfile(ctx, matched, settings, claims)
		return matched, false, nil
	}
	if !settings.AutoCreate {
		return sqlc.User{}, false, errors.New("not_provisioned")
	}
	user, err := s.createOIDCUser(ctx, settings, claims)
	if err != nil {
		return sqlc.User{}, false, err
	}
	created = true
	if subject != "" {
		if err := s.queries.BindUserOIDCIdentity(ctx, sqlc.BindUserOIDCIdentityParams{
			Issuer:  settings.Issuer,
			Subject: subject,
			UserID:  user.ID,
		}); err != nil {
			return sqlc.User{}, false, err
		}
	}
	return user, created, nil
}

func (s *Server) matchOIDCUser(ctx context.Context, settings sqlc.OidcSetting, claims map[string]any) (sqlc.User, error) {
	var found []sqlc.User
	add := func(user sqlc.User, err error) error {
		if err == nil {
			found = append(found, user)
			return nil
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if email := eoidc.ClaimString(claims, settings.EmailClaim); email != "" {
		if err := add(s.queries.GetUserByEmail(ctx, optionalText(email))); err != nil {
			return sqlc.User{}, err
		}
	}
	if username := eoidc.ClaimString(claims, settings.UsernameClaim); username != "" {
		if err := add(s.queries.GetUserByUsername(ctx, username)); err != nil {
			return sqlc.User{}, err
		}
	}
	if phone := eoidc.ClaimString(claims, settings.PhoneClaim); phone != "" {
		if err := add(s.queries.GetUserByPhone(ctx, optionalText(phone))); err != nil {
			return sqlc.User{}, err
		}
	}
	if len(found) == 0 {
		return sqlc.User{}, nil
	}
	first := found[0]
	for _, user := range found[1:] {
		if user.ID != first.ID {
			return sqlc.User{}, errors.New("ambiguous_user")
		}
	}
	return first, nil
}

func (s *Server) createOIDCUser(ctx context.Context, settings sqlc.OidcSetting, claims map[string]any) (sqlc.User, error) {
	username := eoidc.ClaimString(claims, settings.UsernameClaim)
	if username == "" {
		username = eoidc.ClaimString(claims, settings.EmailClaim)
	}
	if username == "" {
		username = eoidc.ClaimString(claims, settings.SubjectClaim)
	}
	if username == "" {
		return sqlc.User{}, errors.New("missing_username")
	}
	display := eoidc.ClaimString(claims, "name")
	if display == "" {
		display = username
	}
	plain, _, err := auth.NewToken()
	if err != nil {
		return sqlc.User{}, err
	}
	hash, err := auth.HashPassword(plain)
	if err != nil {
		return sqlc.User{}, err
	}
	user, err := s.queries.CreateUser(ctx, sqlc.CreateUserParams{
		Username:     username,
		PasswordHash: hash,
		DisplayName:  display,
		Role:         "member",
		Phone:        optionalText(eoidc.ClaimString(claims, settings.PhoneClaim)),
	})
	if err != nil {
		if isUniqueViolation(err) {
			suffix, suffixErr := randomHex(3)
			if suffixErr != nil {
				return sqlc.User{}, suffixErr
			}
			user, err = s.queries.CreateUser(ctx, sqlc.CreateUserParams{
				Username:     username + "-" + suffix,
				PasswordHash: hash,
				DisplayName:  display,
				Role:         "member",
				Phone:        optionalText(eoidc.ClaimString(claims, settings.PhoneClaim)),
			})
		}
		if err != nil {
			return sqlc.User{}, err
		}
	}
	if email := eoidc.ClaimString(claims, settings.EmailClaim); email != "" {
		_ = s.queries.UpdateUserEmail(ctx, sqlc.UpdateUserEmailParams{ID: user.ID, Email: optionalText(email)})
		user.Email = optionalText(email)
	}
	return user, nil
}

func (s *Server) fillOIDCProfile(ctx context.Context, user sqlc.User, settings sqlc.OidcSetting, claims map[string]any) error {
	if !user.Email.Valid {
		if email := eoidc.ClaimString(claims, settings.EmailClaim); email != "" {
			return s.queries.UpdateUserEmail(ctx, sqlc.UpdateUserEmailParams{ID: user.ID, Email: optionalText(email)})
		}
	}
	return nil
}

func (s *Server) syncOIDCAccess(ctx context.Context, settings sqlc.OidcSetting, user sqlc.User, claims map[string]any, created bool) error {
	if settings.SyncRoles {
		role, matched := eoidc.MapRole(eoidc.ClaimNames(claims, settings.RoleClaim))
		if !matched && created {
			role, matched = eoidc.MapRole(settings.DefaultRoles)
		}
		if matched && role != user.Role {
			if user.Role == "admin" && role != "admin" {
				admins, err := s.queries.CountAdmins(ctx)
				if err != nil {
					return err
				}
				if admins <= 1 {
					return nil
				}
			}
			if _, err := s.queries.UpdateUser(ctx, sqlc.UpdateUserParams{
				ID:           user.ID,
				DisplayName:  user.DisplayName,
				Role:         role,
				WecomUserid:  user.WecomUserid,
				FeishuOpenID: user.FeishuOpenID,
				Phone:        user.Phone,
			}); err != nil {
				return err
			}
		}
	}
	if settings.SyncTeams {
		names := eoidc.ClaimNames(claims, settings.TeamClaim)
		var teamIDs []pgtype.UUID
		for _, name := range names {
			team, err := s.queries.GetTeamByName(ctx, name)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					continue
				}
				return err
			}
			teamIDs = append(teamIDs, team.ID)
		}
		if len(teamIDs) == 0 && created {
			teamIDs = settings.DefaultTeamIds
		}
		if len(teamIDs) > 0 {
			if err := s.queries.DeleteUserTeamMemberships(ctx, user.ID); err != nil {
				return err
			}
			for _, teamID := range teamIDs {
				if err := s.queries.AddTeamMember(ctx, sqlc.AddTeamMemberParams{TeamID: teamID, UserID: user.ID}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *Server) oidcSettingsResponse(r *http.Request, settings sqlc.OidcSetting) oidcSettingsResponse {
	teamIDs := make([]string, 0, len(settings.DefaultTeamIds))
	for _, id := range settings.DefaultTeamIds {
		teamIDs = append(teamIDs, formatUUID(id))
	}
	return oidcSettingsResponse{
		Enabled:         settings.Enabled,
		Issuer:          settings.Issuer,
		ClientID:        settings.ClientID,
		ClientSecretSet: len(settings.ClientSecretCiphertext) > 0,
		EmailClaim:      settings.EmailClaim,
		UsernameClaim:   settings.UsernameClaim,
		PhoneClaim:      settings.PhoneClaim,
		SubjectClaim:    settings.SubjectClaim,
		Scopes:          settings.Scopes,
		AutoCreate:      settings.AutoCreate,
		ForceSSO:        settings.ForceSso,
		SyncRoles:       settings.SyncRoles,
		RoleClaim:       settings.RoleClaim,
		DefaultRoles:    settings.DefaultRoles,
		SyncTeams:       settings.SyncTeams,
		TeamClaim:       settings.TeamClaim,
		DefaultTeamIDs:  teamIDs,
		RedirectURL:     requestOrigin(r) + "/api/v1/oidc/callback",
	}
}

func verifierProviderUserInfo(ctx context.Context, issuer string, cfg *oauth2.Config, token *oauth2.Token) (map[string]any, error) {
	provider, err := gooidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, err
	}
	info, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		return nil, err
	}
	claims := map[string]any{}
	if err := info.Claims(&claims); err != nil {
		return nil, err
	}
	return claims, nil
}

func missingMatchClaim(settings sqlc.OidcSetting, claims map[string]any) bool {
	if settings.EmailClaim != "" && eoidc.ClaimString(claims, settings.EmailClaim) == "" {
		return true
	}
	if settings.UsernameClaim != "" && eoidc.ClaimString(claims, settings.UsernameClaim) == "" {
		return true
	}
	return false
}

func requestOrigin(r *http.Request) string {
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		if r.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	return proto + "://" + host
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func fallback(value, defaultValue string) string {
	if strings.TrimSpace(value) == "" {
		return defaultValue
	}
	return strings.TrimSpace(value)
}

func cleanNames(values []string) []string {
	return eoidc.ClaimNames(map[string]any{"v": values}, "v")
}

func emptyIfNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func parseUUIDList(values []string) ([]pgtype.UUID, error) {
	out := make([]pgtype.UUID, 0, len(values))
	for _, value := range values {
		id, err := parseUUID(value)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}
