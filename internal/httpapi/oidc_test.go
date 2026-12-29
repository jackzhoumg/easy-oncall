package httpapi

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

func TestAuthMethodsHideOIDCWhenDisabled(t *testing.T) {
	srv := newTestServer(t)
	res := doJSON(t, srv, "", http.MethodGet, "/api/v1/auth/methods", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("got %d body %s", res.Code, res.Body.String())
	}
	var body struct {
		OIDCEnabled bool `json:"oidc_enabled"`
		ForceSSO    bool `json:"force_sso"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.OIDCEnabled || body.ForceSSO {
		t.Fatalf("disabled oidc must stay hidden, got %+v", body)
	}
}

func TestOIDCLoginBindsExistingUserAndIssuesSession(t *testing.T) {
	srv := newTestServer(t)
	idp := newFakeOIDCProvider(t, fakeOIDCUser{
		Subject:           "ak-admin",
		PreferredUsername: "admin",
		Email:             "admin@example.com",
		Name:              "Admin",
	})
	cookie := login(t, srv, "admin", "admin-pass")
	saveOIDC(t, srv, cookie, idp, map[string]any{
		"enabled":        true,
		"issuer":         idp.URL,
		"client_id":      "easy-oncall",
		"client_secret":  "oidc-secret",
		"email_claim":    "email",
		"username_claim": "preferred_username",
		"phone_claim":    "phone_number",
		"subject_claim":  "sub",
		"auto_create":    false,
		"force_sso":      false,
		"sync_roles":     false,
		"sync_teams":     false,
	})

	start := doJSON(t, srv, "", http.MethodGet, "/api/v1/oidc/start", nil)
	if start.Code != http.StatusFound {
		t.Fatalf("start got %d body %s", start.Code, start.Body.String())
	}
	callback := finishOIDC(t, srv, idp, start.Header.Get("Location"))
	if callback.Code != http.StatusFound {
		t.Fatalf("callback got %d body %s", callback.Code, callback.Body.String())
	}
	session := sessionCookie(t, callback, srv.CookieName)
	me := doJSON(t, srv, session.Value, http.MethodGet, "/api/v1/me", nil)
	if me.Code != http.StatusOK {
		t.Fatalf("me got %d body %s", me.Code, me.Body.String())
	}
	var user struct {
		Username string `json:"username"`
	}
	if err := json.Unmarshal(me.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	if user.Username != "admin" {
		t.Fatalf("bound username = %q", user.Username)
	}
}

func TestOIDCRejectsUnknownUserWhenAutoCreateDisabled(t *testing.T) {
	srv := newTestServer(t)
	idp := newFakeOIDCProvider(t, fakeOIDCUser{
		Subject:           "ak-nobody",
		PreferredUsername: "nobody",
		Email:             "nobody@example.com",
	})
	cookie := login(t, srv, "admin", "admin-pass")
	saveOIDC(t, srv, cookie, idp, defaultOIDCSettings(idp))

	start := doJSON(t, srv, "", http.MethodGet, "/api/v1/oidc/start", nil)
	callback := finishOIDC(t, srv, idp, start.Header.Get("Location"))
	if callback.Code != http.StatusFound {
		t.Fatalf("callback got %d body %s", callback.Code, callback.Body.String())
	}
	if loc := callback.Header.Get("Location"); !strings.Contains(loc, "oidc_error=") {
		t.Fatalf("unknown user must bounce back to login, location=%s", loc)
	}
}

func TestOIDCAutoCreateMakesMember(t *testing.T) {
	srv := newTestServer(t)
	idp := newFakeOIDCProvider(t, fakeOIDCUser{
		Subject:           "ak-alice",
		PreferredUsername: "alice",
		Email:             "alice@example.com",
		Name:              "Alice",
	})
	cookie := login(t, srv, "admin", "admin-pass")
	settings := defaultOIDCSettings(idp)
	settings["auto_create"] = true
	saveOIDC(t, srv, cookie, idp, settings)

	start := doJSON(t, srv, "", http.MethodGet, "/api/v1/oidc/start", nil)
	callback := finishOIDC(t, srv, idp, start.Header.Get("Location"))
	session := sessionCookie(t, callback, srv.CookieName)
	me := doJSON(t, srv, session.Value, http.MethodGet, "/api/v1/me", nil)
	if me.Code != http.StatusOK {
		t.Fatalf("me got %d body %s", me.Code, me.Body.String())
	}
	var user struct {
		Username string `json:"username"`
		Role     string `json:"role"`
	}
	if err := json.Unmarshal(me.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	if user.Username != "alice" || user.Role != "member" {
		t.Fatalf("auto created user = %+v", user)
	}
}

func TestForceSSOBlocksMemberPasswordLogin(t *testing.T) {
	srv := newTestServer(t)
	idp := newFakeOIDCProvider(t, fakeOIDCUser{Subject: "ak-member", PreferredUsername: "member"})
	cookie := login(t, srv, "admin", "admin-pass")
	settings := defaultOIDCSettings(idp)
	settings["force_sso"] = true
	saveOIDC(t, srv, cookie, idp, settings)

	member := doJSON(t, srv, "", http.MethodPost, "/api/v1/login", map[string]any{
		"username": "member",
		"password": "member-pass",
	})
	if member.Code != http.StatusForbidden {
		t.Fatalf("member password login got %d body %s", member.Code, member.Body.String())
	}
	admin := doJSON(t, srv, "", http.MethodPost, "/api/v1/login", map[string]any{
		"username": "admin",
		"password": "admin-pass",
	})
	if admin.Code != http.StatusOK {
		t.Fatalf("admin password login must remain available, got %d body %s", admin.Code, admin.Body.String())
	}
}

func TestOIDCRoleAndTeamSyncOnLogin(t *testing.T) {
	srv := newTestServer(t)
	idp := newFakeOIDCProvider(t, fakeOIDCUser{
		Subject:           "ak-member",
		PreferredUsername: "member",
		Email:             "member@example.com",
		Roles:             []string{"Admin"},
		Teams:             []string{"platform"},
	})
	cookie := login(t, srv, "admin", "admin-pass")
	team := doJSON(t, srv, cookie, http.MethodPost, "/api/v1/teams", map[string]any{
		"name":       "platform",
		"member_ids": []string{},
	})
	if team.Code != http.StatusCreated && team.Code != http.StatusOK {
		t.Fatalf("create team got %d body %s", team.Code, team.Body.String())
	}
	settings := defaultOIDCSettings(idp)
	settings["sync_roles"] = true
	settings["role_claim"] = "roles"
	settings["sync_teams"] = true
	settings["team_claim"] = "teams"
	saveOIDC(t, srv, cookie, idp, settings)

	start := doJSON(t, srv, "", http.MethodGet, "/api/v1/oidc/start", nil)
	callback := finishOIDC(t, srv, idp, start.Header.Get("Location"))
	session := sessionCookie(t, callback, srv.CookieName)
	me := doJSON(t, srv, session.Value, http.MethodGet, "/api/v1/me", nil)
	var user struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal(me.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	if user.Role != "admin" {
		t.Fatalf("synced role = %q", user.Role)
	}
}

type fakeOIDCUser struct {
	Subject           string
	PreferredUsername string
	Email             string
	Phone             string
	Name              string
	Roles             []string
	Teams             []string
}

type fakeOIDCProvider struct {
	*httptest.Server
	key   *rsa.PrivateKey
	user  fakeOIDCUser
	codes map[string]string
}

func newFakeOIDCProvider(t *testing.T, user fakeOIDCUser) *fakeOIDCProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeOIDCProvider{key: key, user: user, codes: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                p.URL,
			"authorization_endpoint":                p.URL + "/authorize",
			"token_endpoint":                        p.URL + "/token",
			"jwks_uri":                              p.URL + "/jwks",
			"userinfo_endpoint":                     p.URL + "/userinfo",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{
			Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "test", Algorithm: "RS256", Use: "sig"}},
		})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		code := "code-" + user.Subject
		p.codes[code] = r.URL.Query().Get("nonce")
		redirect, _ := url.Parse(r.URL.Query().Get("redirect_uri"))
		q := redirect.Query()
		q.Set("code", code)
		q.Set("state", r.URL.Query().Get("state"))
		redirect.RawQuery = q.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		nonce := p.codes[r.Form.Get("code")]
		raw := p.signIDToken(t, nonce)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-" + user.Subject,
			"token_type":   "Bearer",
			"expires_in":   300,
			"id_token":     raw,
		})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(p.claims(""))
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

func (p *fakeOIDCProvider) claims(nonce string) map[string]any {
	claims := map[string]any{
		"sub":                p.user.Subject,
		"preferred_username": p.user.PreferredUsername,
		"email":              p.user.Email,
		"phone_number":       p.user.Phone,
		"name":               p.user.Name,
		"roles":              p.user.Roles,
		"teams":              p.user.Teams,
	}
	if nonce != "" {
		claims["nonce"] = nonce
	}
	return claims
}

func (p *fakeOIDCProvider) signIDToken(t *testing.T, nonce string) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: p.key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "test"))
	if err != nil {
		t.Fatal(err)
	}
	claims := p.claims(nonce)
	claims["iss"] = p.URL
	claims["aud"] = "easy-oncall"
	claims["exp"] = time.Now().Add(5 * time.Minute).Unix()
	claims["iat"] = time.Now().Unix()
	raw, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func defaultOIDCSettings(idp *fakeOIDCProvider) map[string]any {
	return map[string]any{
		"enabled":        true,
		"issuer":         idp.URL,
		"client_id":      "easy-oncall",
		"client_secret":  "oidc-secret",
		"email_claim":    "email",
		"username_claim": "preferred_username",
		"phone_claim":    "phone_number",
		"subject_claim":  "sub",
		"auto_create":    false,
		"force_sso":      false,
		"sync_roles":     false,
		"sync_teams":     false,
	}
}

func saveOIDC(t *testing.T, srv *testServer, cookie string, idp *fakeOIDCProvider, body map[string]any) {
	t.Helper()
	res := doJSON(t, srv, cookie, http.MethodPut, "/api/v1/settings/oidc", body)
	if res.Code != http.StatusOK {
		t.Fatalf("save oidc got %d body %s", res.Code, res.Body.String())
	}
}

func finishOIDC(t *testing.T, srv *testServer, idp *fakeOIDCProvider, authorizeURL string) jsonResult {
	t.Helper()
	client := &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	authRes, err := client.Get(authorizeURL)
	if err != nil {
		t.Fatal(err)
	}
	defer authRes.Body.Close()
	callbackURL := authRes.Request.URL
	if authRes.StatusCode == http.StatusFound {
		callbackURL, err = url.Parse(authRes.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(http.MethodGet, callbackURL.RequestURI(), nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	return jsonResult{Code: rec.Code, Header: rec.Header(), Body: rec.Body}
}
