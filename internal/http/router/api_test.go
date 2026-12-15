package router

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/config"
	"github.com/oig-police/oig-web/internal/evidence"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository/memory"
	"github.com/oig-police/oig-web/internal/service"
	"golang.org/x/oauth2"
)

var apiTestNow = time.Date(2026, 10, 9, 9, 0, 0, 0, time.UTC)

func apiClock() time.Time { return apiTestNow }

func buildAPIRouter(t *testing.T, role model.Role) (*gin.Engine, string) {
	t.Helper()
	engine, token, _ := buildAPITestFixture(t, role)
	return engine, token
}

const apiTestSecret = "01234567890123456789012345678901"

func buildAPITestFixture(t *testing.T, role model.Role) (*gin.Engine, string, *memory.Store) {
	t.Helper()
	return buildAPITestFixtureWithOrigins(t, role, []string{"http://localhost:3000"})
}

func buildAPITestFixtureWithOrigins(t *testing.T, role model.Role, origins []string) (*gin.Engine, string, *memory.Store) {
	t.Helper()
	return buildAPITestFixtureWithLogger(t, role, origins, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func buildAPITestFixtureWithLogger(t *testing.T, role model.Role, origins []string, log *slog.Logger) (*gin.Engine, string, *memory.Store) {
	t.Helper()
	store := memory.New()
	user := model.User{UserID: "usr_test", DiscordID: "discord_test", DisplayName: "Tester", Role: role}
	store.SeedUsers(user)
	store.SeedMembers(model.PoliceMember{MemberID: "mem_1", PoliceID: "P-001", Generation: 12, FullName: "Test Officer", Department: "OIG", EmploymentStatus: "รับราชการ"})
	policy := authz.New()
	evidenceStore, err := evidence.NewLocal(t.TempDir(), 1024)
	if err != nil {
		t.Fatal(err)
	}
	authService := service.NewAuthService(store, oauth2.Config{ClientID: "client", RedirectURL: "http://localhost:18080/api/v1/auth/discord/callback", Endpoint: oauth2.Endpoint{AuthURL: "https://discord.example/authorize", TokenURL: "https://discord.example/token"}}, "https://discord.example/users/@me", apiTestSecret, 15*time.Minute, apiClock)
	passkeys, err := service.NewPasskeyService(store, authService, "http://localhost:3000")
	if err != nil {
		t.Fatal(err)
	}
	memberService := service.NewMemberService(store, policy, apiClock)
	penaltyService := service.NewPenaltyService(store, evidenceStore, policy, apiClock)
	adminService := service.NewAdminService(store, policy, apiClock).WithImageStorage(evidenceStore)
	cfg := config.Config{AppEnv: "test", CORSAllowedOrigins: origins, JWTExpiration: 15 * time.Minute, EvidenceMaxBytes: 1024}
	router := New(cfg, log, checkerStub{}, Dependencies{Auth: authService, Passkey: passkeys, Password: service.NewPasswordService(store, authService, false), Members: memberService, Penalties: penaltyService, Admin: adminService, Policy: policy})
	return router, apiTestToken(t, user), store
}

func apiTestToken(t *testing.T, user model.User) string {
	t.Helper()
	claims := service.TokenClaims{Role: user.Role, TokenVersion: user.TokenVersion, RegisteredClaims: jwt.RegisteredClaims{Issuer: "oig-api", Subject: user.UserID, Audience: jwt.ClaimStrings{"oig-frontend"}, IssuedAt: jwt.NewNumericDate(apiTestNow), ExpiresAt: jwt.NewNumericDate(apiTestNow.Add(15 * time.Minute))}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(apiTestSecret))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestPasskeyHTTPRoutes(t *testing.T) {
	engine, token := buildAPIRouter(t, model.RoleOwner)
	request := func(method, path, origin, bearer, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		result := httptest.NewRecorder()
		engine.ServeHTTP(result, req)
		return result
	}
	const origin = "http://localhost:3000"
	const login = "/api/v1/auth/passkey/login/"
	const registration = "/api/v1/auth/passkey/register/"
	const policeID = `{"policeId":"0012"}`
	if resp := request(http.MethodPost, login+"begin", "https://different.example", "", policeID); resp.Code != http.StatusForbidden {
		t.Fatalf("cross-origin begin got %d: %s", resp.Code, resp.Body)
	}
	if resp := request(http.MethodPost, registration+"begin", origin, "", ""); resp.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous registration got %d: %s", resp.Code, resp.Body)
	}
	if resp := request(http.MethodPost, registration+"begin", origin, token, ""); resp.Code != http.StatusForbidden {
		t.Fatalf("registration without a link got %d: %s", resp.Code, resp.Body)
	}
	if resp := request(http.MethodPatch, "/api/v1/users/usr_test/police-id", origin, token, policeID); resp.Code != http.StatusOK {
		t.Fatalf("Police ID link got %d: %s", resp.Code, resp.Body)
	}
	for _, path := range []string{login, registration} {
		resp := request(http.MethodPost, path+"begin", origin, token, policeID)
		cookies := resp.Result().Cookies()
		if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"userVerification":"required"`) ||
			len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Path != strings.TrimSuffix(path, "/") ||
			cookies[0].MaxAge != int(service.PasskeyTimeout.Seconds()) || resp.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected response from %s: %d, %s, headers=%v", path, resp.Code, resp.Body, resp.Header())
		}
	}
	if resp := request(http.MethodPost, login+"finish", origin, "", `{}`); resp.Code != http.StatusUnauthorized {
		t.Fatalf("missing assertion or state got %d: %s", resp.Code, resp.Body)
	}
}

func TestPasswordHTTPSetupAndLogin(t *testing.T) {
	engine, token := buildAPIRouter(t, model.RoleOwner)
	request := func(method, path, origin, bearer, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, req)
		return response
	}
	const origin = "http://localhost:3000"
	const setup = "/api/v1/auth/password"
	const login = "/api/v1/auth/password/login"
	const testSecret = "synthetic test password"
	const newPassword = `{"password":"` + testSecret + `"}`
	if res := request(http.MethodPatch, setup, origin, "", newPassword); res.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated setup returned %d", res.Code)
	}
	if res := request(http.MethodPatch, setup, origin, token, newPassword); res.Code != http.StatusForbidden {
		t.Fatalf("unlinked setup returned %d", res.Code)
	}
	if res := request(http.MethodPatch, "/api/v1/users/usr_test/police-id", origin, token, `{"policeId":"0012"}`); res.Code != http.StatusOK {
		t.Fatalf("Police ID link returned %d: %s", res.Code, res.Body)
	}
	if res := request(http.MethodPatch, setup, origin, token, newPassword); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `"hasPassword":true`) || !strings.Contains(res.Body.String(), `"passwordMinLength":8`) {
		t.Fatalf("password setup returned %d: %s", res.Code, res.Body)
	}
	const credentials = `{"policeId":"0012","password":"` + testSecret + `"}`
	if res := request(http.MethodPost, login, "", "", credentials); res.Code != http.StatusForbidden {
		t.Fatalf("login with missing origin returned %d", res.Code)
	}
	if res := request(http.MethodPost, login, origin, "", `{"policeId":"0012","password":"wrong synthetic password"}`); res.Code != http.StatusUnauthorized || len(res.Result().Cookies()) != 0 {
		t.Fatalf("wrong password returned %d or received a cookie", res.Code)
	}
	res := request(http.MethodPost, login, origin, "", credentials)
	cookies := res.Result().Cookies()
	if res.Code != http.StatusOK || len(cookies) != 1 || cookies[0].Name != "oig_access_token" || !cookies[0].HttpOnly {
		t.Fatalf("password login returned %d without an OIG cookie: %s", res.Code, res.Body)
	}
	if body := res.Body.String(); strings.Contains(body, testSecret) || strings.Contains(body, "passwordHash") || strings.Contains(body, cookies[0].Value) {
		t.Fatal("password login returned secret data")
	}
}

func TestMemberListResponseCompatibility(t *testing.T) {
	router, token := buildAPIRouter(t, model.RoleAdmin)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/members?query=Test&genRangeFilter=10-20", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	data, ok := payload["data"].(map[string]any)
	if !ok || data["items"] == nil || data["groupedByGeneration"] == nil || data["pagination"] == nil {
		t.Fatalf("response contract missing fields: %s", recorder.Body.String())
	}
}

func TestUserCreationAcceptsOptionalPoliceIDAndName(t *testing.T) {
	engine, token := buildAPIRouter(t, model.RoleOwner)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/users", strings.NewReader(`{"discordId":"100000000000000001","name":"Test Officer","policeId":"0012","role":"Admin"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if body := recorder.Body.String(); recorder.Code != http.StatusCreated || !strings.Contains(body, `"policeId":"0012"`) || !strings.Contains(body, `"name":"Test Officer"`) {
		t.Fatalf("user creation returned %d: %s", recorder.Code, body)
	}
}

func TestRenameOwnerAccountAndKeepRoleLocked(t *testing.T) {
	engine, token := buildAPIRouter(t, model.RoleOwner)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		result := httptest.NewRecorder()
		engine.ServeHTTP(result, req)
		return result
	}
	if res := request(http.MethodPatch, "/api/v1/users/usr_test/name", `{"name":"New Owner Name"}`); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"name":"New Owner Name"`) {
		t.Fatalf("rename returned %d: %s", res.Code, res.Body)
	}
	if res := request(http.MethodPatch, "/api/v1/users/usr_test/role", `{"role":"Admin"}`); res.Code != http.StatusForbidden {
		t.Fatalf("changing the Owner role returned %d", res.Code)
	}
	if res := request(http.MethodGet, "/api/v1/auth/me", ""); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `"name":"New Owner Name"`) || !strings.Contains(res.Body.String(), `"role":"Owner"`) {
		t.Fatalf("current session returned %d: %s", res.Code, res.Body)
	}
}

func TestAuthenticationAndRBACResponses(t *testing.T) {
	router, token := buildAPIRouter(t, model.RoleGuest)
	tests := []struct {
		name   string
		token  string
		status int
	}{
		{name: "missing token", status: http.StatusUnauthorized},
		{name: "guest forbidden", token: token, status: http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/members", nil)
			if tt.token != "" {
				request.Header.Set("Authorization", "Bearer "+tt.token)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != tt.status || !strings.Contains(recorder.Body.String(), `"error"`) {
				t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestDiscordLoginMissingReturnTo(t *testing.T) {
	router, _ := buildAPIRouter(t, model.RoleAdmin)
	endpoints := []string{
		"/api/v1/auth/discord/login",
		"/api/v1/auth/discord/login?return_to=",
		"/api/v1/auth/discord/login?return_to=%20",
	}

	for _, endpoint := range endpoints {
		request := httptest.NewRequest(http.MethodGet, endpoint, nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusFound {
			t.Fatalf("endpoint %s expected status 302, got %d (body: %s)", endpoint, recorder.Code, recorder.Body.String())
		}
		loc := recorder.Header().Get("Location")
		if !strings.Contains(loc, "discord") || !strings.Contains(loc, "state=") {
			t.Fatalf("unexpected Location header: %q", loc)
		}

		cookies := recorder.Result().Cookies()
		var stateCookie, returnToCookie *http.Cookie
		for _, c := range cookies {
			if c.Name == "oig_oauth_state" {
				stateCookie = c
			}
			if c.Name == "oig_return_to" {
				returnToCookie = c
			}
		}
		if stateCookie == nil || stateCookie.Value == "" {
			t.Fatalf("expected oig_oauth_state cookie to be set")
		}
		if returnToCookie != nil && returnToCookie.Value != "" {
			t.Fatalf("expected oig_return_to cookie to NOT be set, got %v", returnToCookie)
		}
	}
}

func TestDiscordLoginRedirectURIConfiguration(t *testing.T) {
	router, _ := buildAPIRouter(t, model.RoleAdmin)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/login", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusFound {
		t.Fatalf("expected status 302, got %d", recorder.Code)
	}

	loc := recorder.Header().Get("Location")
	if strings.Contains(loc, "script.google.com") || strings.Contains(loc, "macros") {
		t.Fatalf("Location contains legacy Google Apps Script URL: %s", loc)
	}

	parsedURL, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("failed to parse redirect url: %v", err)
	}

	redirectURI := parsedURL.Query().Get("redirect_uri")
	expectedRedirectURI := "http://localhost:18080/api/v1/auth/discord/callback"
	if redirectURI != expectedRedirectURI {
		t.Fatalf("expected redirect_uri = %q, got %q (full URL: %s)", expectedRedirectURI, redirectURI, loc)
	}

	// Verify that the query string contains properly encoded redirect_uri
	if !strings.Contains(loc, "redirect_uri="+url.QueryEscape(expectedRedirectURI)) {
		t.Fatalf("expected encoded redirect_uri in Location header: %s", loc)
	}
}

func TestDiscordLoginValidReturnTo(t *testing.T) {
	router, _ := buildAPIRouter(t, model.RoleAdmin)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/login?return_to=http://localhost:3000/dashboard", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusFound {
		t.Fatalf("expected status 302, got %d", recorder.Code)
	}

	cookies := recorder.Result().Cookies()
	var stateCookie, returnToCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "oig_oauth_state" {
			stateCookie = c
		}
		if c.Name == "oig_return_to" {
			returnToCookie = c
		}
	}
	if stateCookie == nil || stateCookie.Value == "" {
		t.Fatalf("expected oig_oauth_state cookie to be set")
	}
	if returnToCookie == nil {
		t.Fatal("expected oig_return_to cookie to be set")
	}
	unescapedReturnTo, _ := url.QueryUnescape(returnToCookie.Value)
	if unescapedReturnTo != "http://localhost:3000/dashboard" {
		t.Fatalf("expected oig_return_to cookie with destination http://localhost:3000/dashboard, got %q", unescapedReturnTo)
	}
}

func TestDiscordLoginInvalidExternalReturnTo(t *testing.T) {
	router, _ := buildAPIRouter(t, model.RoleAdmin)
	badURLs := []string{
		"https://evil.example.com",
		"http://attacker.com/oauth/steal",
		"http://localhost:18080/api/v1/auth/discord/callback",
		"javascript:alert(1)",
	}

	for _, badURL := range badURLs {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/login?return_to="+url.QueryEscape(badURL), nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("url %q expected status 400, got %d (body: %s)", badURL, recorder.Code, recorder.Body.String())
		}
		if !strings.Contains(recorder.Body.String(), "VALIDATION_ERROR") || !strings.Contains(recorder.Body.String(), "return_to") {
			t.Fatalf("expected validation error for return_to, got %s", recorder.Body.String())
		}
	}
}

func TestOAuthStateGeneration(t *testing.T) {
	router, _ := buildAPIRouter(t, model.RoleAdmin)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/login", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusFound {
		t.Fatalf("expected status 302, got %d", recorder.Code)
	}

	loc := recorder.Header().Get("Location")
	parsedURL, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("failed to parse redirect url: %v", err)
	}
	queryState := parsedURL.Query().Get("state")
	if queryState == "" || !strings.HasPrefix(queryState, "state_") {
		t.Fatalf("expected secure state query param, got %q", queryState)
	}

	cookies := recorder.Result().Cookies()
	var stateCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "oig_oauth_state" {
			stateCookie = c
			break
		}
	}
	if stateCookie == nil || stateCookie.Value != queryState {
		t.Fatalf("cookie state %v does not match query state %q", stateCookie, queryState)
	}
}

func TestOAuthStateMismatch(t *testing.T) {
	router, _ := buildAPIRouter(t, model.RoleAdmin)
	const loginPage = "http://localhost:3000/?discord_login_error=session_expired"

	// A bare request that is not part of a login keeps the plain 401.
	bare := httptest.NewRecorder()
	router.ServeHTTP(bare, httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/callback", nil))
	if bare.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without code or state, got %d", bare.Code)
	}

	for _, tc := range []struct {
		name, target string
		cookies      []*http.Cookie
		location     string
	}{
		{"missing state cookie", "?code=some_code&state=original_state", nil, loginPage},
		{"mismatched state cookie", "?code=some_code&state=attack_state", []*http.Cookie{{Name: "oig_oauth_state", Value: "legit_state"}}, loginPage},
		{"remembered return page", "?code=some_code&state=original_state", []*http.Cookie{{Name: "oig_return_to", Value: url.QueryEscape("http://localhost:3000/?tab=home")}}, "http://localhost:3000/?discord_login_error=session_expired&tab=home"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/callback"+tc.target, nil)
			for _, cookie := range tc.cookies {
				request.AddCookie(cookie)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != tc.location {
				t.Fatalf("status=%d location=%q body=%s", recorder.Code, recorder.Header().Get("Location"), recorder.Body)
			}
			for _, cookie := range recorder.Result().Cookies() {
				if cookie.MaxAge >= 0 {
					t.Fatalf("cookie %s should be cleared", cookie.Name)
				}
			}
		})
	}
}

func TestOAuthStateMismatchPicksOriginServedFromRequestHost(t *testing.T) {
	engine, _, _ := buildAPITestFixtureWithOrigins(t, model.RoleAdmin, []string{"http://localhost:3000", "https://oig.example"})
	request := httptest.NewRequest(http.MethodGet, "https://oig.example/api/v1/auth/discord/callback?code=c&state=s", nil)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != "https://oig.example/?discord_login_error=session_expired" {
		t.Fatalf("status=%d location=%q", recorder.Code, recorder.Header().Get("Location"))
	}
	// With several origins and no matching host there is nothing safe to redirect to.
	other := httptest.NewRecorder()
	engine.ServeHTTP(other, httptest.NewRequest(http.MethodGet, "http://elsewhere.example/api/v1/auth/discord/callback?code=c&state=s", nil))
	if other.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for an unknown host, got %d", other.Code)
	}
}

func TestDiscordCodeExchangeFailureIsLoggedAndReturnsToSignIn(t *testing.T) {
	var logs strings.Builder
	engine, _, _ := buildAPITestFixtureWithLogger(t, model.RoleAdmin, []string{"http://localhost:3000"}, slog.New(slog.NewTextHandler(&logs, nil)))
	client := &http.Client{Transport: discordTestTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusUnauthorized, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":"invalid_client"}`))}, nil
	})}
	for _, tc := range []struct {
		name, returnTo, location string
		status                   int
	}{
		{"browser login", "http://localhost:3000/", "http://localhost:3000/?discord_login_error=discord_failed", http.StatusSeeOther},
		{"API login", "", "", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/callback?code=c&state=s", nil)
			request = request.WithContext(context.WithValue(request.Context(), oauth2.HTTPClient, client))
			request.AddCookie(&http.Cookie{Name: "oig_oauth_state", Value: "s"})
			if tc.returnTo != "" {
				request.AddCookie(&http.Cookie{Name: "oig_return_to", Value: url.QueryEscape(tc.returnTo)})
			}
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			if recorder.Code != tc.status || recorder.Header().Get("Location") != tc.location {
				t.Fatalf("status=%d location=%q body=%s", recorder.Code, recorder.Header().Get("Location"), recorder.Body)
			}
		})
	}
	if !strings.Contains(logs.String(), "invalid_client") {
		t.Fatalf("expected the Discord reason in the request log, got %q", logs.String())
	}
}

func TestDiscord429ReturnsToSignInWithRateLimitMessage(t *testing.T) {
	var logs strings.Builder
	engine, _, _ := buildAPITestFixtureWithLogger(t, model.RoleAdmin, []string{"http://localhost:3000"}, slog.New(slog.NewTextHandler(&logs, nil)))
	client := &http.Client{Transport: discordTestTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{Status: "429 Too Many Requests", StatusCode: http.StatusTooManyRequests, Header: http.Header{"Content-Type": {"text/plain"}}, Body: io.NopCloser(strings.NewReader("You are being blocked from accessing our API temporarily due to exceeding global rate limits"))}, nil
	})}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/callback?code=c&state=s", nil)
	request = request.WithContext(context.WithValue(request.Context(), oauth2.HTTPClient, client))
	request.AddCookie(&http.Cookie{Name: "oig_oauth_state", Value: "s"})
	request.AddCookie(&http.Cookie{Name: "oig_return_to", Value: url.QueryEscape("http://localhost:3000/")})
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != "http://localhost:3000/?discord_login_error=discord_rate_limited" {
		t.Fatalf("status=%d location=%q body=%s", recorder.Code, recorder.Header().Get("Location"), recorder.Body)
	}
	if !strings.Contains(logs.String(), "429") {
		t.Fatalf("expected the Discord status in the request log, got %q", logs.String())
	}
}

func TestOAuthCallbackCancelledAtDiscord(t *testing.T) {
	router, _ := buildAPIRouter(t, model.RoleAdmin)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/callback?error=access_denied&state=legit_state", nil)
	request.AddCookie(&http.Cookie{Name: "oig_oauth_state", Value: "legit_state"})
	request.AddCookie(&http.Cookie{Name: "oig_return_to", Value: url.QueryEscape("http://localhost:3000/")})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != "http://localhost:3000/?discord_login_error=discord_cancelled" {
		t.Fatalf("status=%d location=%q body=%s", recorder.Code, recorder.Header().Get("Location"), recorder.Body)
	}
}

func TestOAuthCallbackMissingCode(t *testing.T) {
	router, _ := buildAPIRouter(t, model.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/callback?state=legit_state", nil)
	req.AddCookie(&http.Cookie{Name: "oig_oauth_state", Value: "legit_state"})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when code is missing, got %d (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "VALIDATION_ERROR") || !strings.Contains(rec.Body.String(), "code") {
		t.Fatalf("expected VALIDATION_ERROR for code, got %s", rec.Body.String())
	}
}

type discordTestTransport func(*http.Request) (*http.Response, error)

func (f discordTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestDiscordCallbackReturnTo(t *testing.T) {
	engine, _ := buildAPIRouter(t, model.RoleAdmin)
	const frontend = "http://localhost:3000/?tab=home#top"
	for _, tc := range []struct {
		name, discordID, returnTo, location string
		status                              int
		setsAccessCookie                    bool
	}{
		{"unregistered browser login", "unregistered", frontend, "http://localhost:3000/?discord_login_error=account_not_registered&tab=home#top", http.StatusSeeOther, false},
		{"unregistered API login", "unregistered", "", "", http.StatusForbidden, false},
		{"unregistered with disallowed return", "unregistered", "https://other.example/", "", http.StatusForbidden, false},
		{"registered browser login", "discord_test", frontend, frontend, http.StatusSeeOther, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: discordTestTransport(func(req *http.Request) (*http.Response, error) {
				var body string
				switch req.URL.Path {
				case "/token":
					body = `{"access_token":"mock_token","token_type":"Bearer"}`
				case "/users/@me":
					body = `{"id":"` + tc.discordID + `","username":"test"}`
				default:
					t.Fatalf("unexpected Discord route %s", req.URL.Path)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/discord/callback?code=mock_code&state=mock_state", nil)
			request = request.WithContext(context.WithValue(request.Context(), oauth2.HTTPClient, client))
			request.AddCookie(&http.Cookie{Name: "oig_oauth_state", Value: "mock_state"})
			if tc.returnTo != "" {
				request.AddCookie(&http.Cookie{Name: "oig_return_to", Value: url.QueryEscape(tc.returnTo)})
			}
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			if recorder.Code != tc.status || recorder.Header().Get("Location") != tc.location {
				t.Fatalf("status=%d, location=%q, body=%s", recorder.Code, recorder.Header().Get("Location"), recorder.Body)
			}
			cookies := make(map[string]*http.Cookie)
			for _, cookie := range recorder.Result().Cookies() {
				cookies[cookie.Name] = cookie
			}
			if (cookies["oig_access_token"] != nil) != tc.setsAccessCookie {
				t.Fatal("unexpected access cookie state")
			}
			if state := cookies["oig_oauth_state"]; state == nil || state.MaxAge >= 0 {
				t.Fatal("expected state cookie to be cleared")
			}
			if destination := cookies["oig_return_to"]; tc.returnTo != "" && (destination == nil || destination.MaxAge >= 0) {
				t.Fatal("expected return cookie to be cleared")
			}
		})
	}
}

func TestJWTValidationBearerAndCookie(t *testing.T) {
	router, token := buildAPIRouter(t, model.RoleAdmin)

	// 1. Authorization: Bearer
	reqBearer := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	reqBearer.Header.Set("Authorization", "Bearer "+token)
	recBearer := httptest.NewRecorder()
	router.ServeHTTP(recBearer, reqBearer)
	if recBearer.Code != http.StatusOK {
		t.Fatalf("expected 200 with Bearer token, got %d", recBearer.Code)
	}
	if !strings.Contains(recBearer.Body.String(), "usr_test") {
		t.Fatalf("expected response to contain user details, got %s", recBearer.Body.String())
	}

	// 2. Cookie authentication
	reqCookie := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	reqCookie.AddCookie(&http.Cookie{Name: "oig_access_token", Value: token})
	recCookie := httptest.NewRecorder()
	router.ServeHTTP(recCookie, reqCookie)
	if recCookie.Code != http.StatusOK {
		t.Fatalf("expected 200 with cookie authentication, got %d", recCookie.Code)
	}
}

func TestJWTValidationExpired(t *testing.T) {
	router, _ := buildAPIRouter(t, model.RoleAdmin)
	secret := "01234567890123456789012345678901"

	// Create expired claims (expired 1 hour ago)
	claims := service.TokenClaims{
		Role:         model.RoleAdmin,
		TokenVersion: 0,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "oig-api",
			Subject:   "usr_test",
			Audience:  jwt.ClaimStrings{"oig-frontend"},
			IssuedAt:  jwt.NewNumericDate(apiTestNow.Add(-2 * time.Hour)),
			ExpiresAt: jwt.NewNumericDate(apiTestNow.Add(-1 * time.Hour)),
		},
	}
	expiredToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+expiredToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for expired JWT, got %d (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "UNAUTHORIZED") {
		t.Fatalf("expected UNAUTHORIZED code, got %s", rec.Body.String())
	}
}

func TestRoleAuthorizationHierarchy(t *testing.T) {
	routerScreener, tokenScreener := buildAPIRouter(t, model.RoleScreener)
	routerAdmin, tokenAdmin := buildAPIRouter(t, model.RoleAdmin)
	routerOwner, tokenOwner := buildAPIRouter(t, model.RoleOwner)

	// Screener trying to write user roles -> forbidden
	if got := doJSON(routerScreener, http.MethodPatch, "/api/v1/users/usr_target/role", tokenScreener, `{"role":"Guest"}`).Code; got != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for Screener role change, got %d", got)
	}
	// Admin passes authorization; the unknown target is reported as missing.
	if got := doJSON(routerAdmin, http.MethodPatch, "/api/v1/users/usr_target/role", tokenAdmin, `{"role":"Guest"}`).Code; got != http.StatusNotFound {
		t.Fatalf("expected 404 for Admin role change of an unknown user, got %d", got)
	}

	// Owner reading users -> allowed
	reqOwner := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	reqOwner.Header.Set("Authorization", "Bearer "+tokenOwner)
	recOwner := httptest.NewRecorder()
	routerOwner.ServeHTTP(recOwner, reqOwner)
	if recOwner.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for Owner reading users, got %d (body: %s)", recOwner.Code, recOwner.Body.String())
	}
}

func doJSON(router *gin.Engine, method, path, token, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestAnnouncementRoutesAreOwnerWriteOnly(t *testing.T) {
	body := `{"title":"Notice","content":"Body","imageUrls":["https://example.com/a.png"],"authorName":"spoofed","authorRole":"Owner"}`

	owner, ownerToken := buildAPIRouter(t, model.RoleOwner)
	created := doJSON(owner, http.MethodPost, "/api/v1/announcements", ownerToken, body)
	if created.Code != http.StatusCreated || !strings.Contains(created.Body.String(), `"authorName":"Tester"`) {
		t.Fatalf("owner create status = %d, body = %s", created.Code, created.Body.String())
	}
	listed := doJSON(owner, http.MethodGet, "/api/v1/announcements", ownerToken, "")
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"Notice"`) {
		t.Fatalf("list status = %d, body = %s", listed.Code, listed.Body.String())
	}

	admin, adminToken := buildAPIRouter(t, model.RoleAdmin)
	if got := doJSON(admin, http.MethodPost, "/api/v1/announcements", adminToken, body).Code; got != http.StatusForbidden {
		t.Fatalf("admin create status = %d, want 403", got)
	}
	if got := doJSON(admin, http.MethodGet, "/api/v1/announcements", adminToken, "").Code; got != http.StatusOK {
		t.Fatalf("admin list status = %d, want 200", got)
	}
	if got := doJSON(owner, http.MethodPost, "/api/v1/announcements", ownerToken, `{"title":"x","imageUrls":["javascript:alert(1)"]}`).Code; got != http.StatusBadRequest {
		t.Fatalf("unsafe image status = %d, want 400", got)
	}
}

func TestScreenerCannotDeleteMemberOrPardon(t *testing.T) {
	router, token := buildAPIRouter(t, model.RoleScreener)
	if got := doJSON(router, http.MethodDelete, "/api/v1/members/mem_1", token, "").Code; got != http.StatusForbidden {
		t.Fatalf("screener delete member status = %d, want 403", got)
	}
	if got := doJSON(router, http.MethodPost, "/api/v1/penalties/pen_x/pardon", token, `{"reason":"r"}`).Code; got != http.StatusForbidden {
		t.Fatalf("screener pardon status = %d, want 403", got)
	}
}

func TestMemberPatchWithOnlyPoliceIDIsAccepted(t *testing.T) {
	router, token := buildAPIRouter(t, model.RoleAdmin)
	recorder := doJSON(router, http.MethodPatch, "/api/v1/members/mem_1", token, `{"policeId":"P-777"}`)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"policeId":"P-777"`) {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestUserCreationRoute(t *testing.T) {
	body := `{"discordId":"123456789012345678","role":"Admin"}`
	owner, ownerToken := buildAPIRouter(t, model.RoleOwner)
	created := doJSON(owner, http.MethodPost, "/api/v1/users", ownerToken, body)
	if created.Code != http.StatusCreated || !strings.Contains(created.Body.String(), `"role":"Admin"`) {
		t.Fatalf("owner create status = %d, body = %s", created.Code, created.Body.String())
	}
	if got := doJSON(owner, http.MethodPost, "/api/v1/users", ownerToken, body).Code; got != http.StatusConflict {
		t.Fatalf("duplicate status = %d, want 409", got)
	}
	if got := doJSON(owner, http.MethodPost, "/api/v1/users", ownerToken, `{"discordId":"1","role":"Admin"}`).Code; got != http.StatusBadRequest {
		t.Fatalf("invalid ID status = %d, want 400", got)
	}
	admin, adminToken := buildAPIRouter(t, model.RoleAdmin)
	if got := doJSON(admin, http.MethodPost, "/api/v1/users", adminToken, body).Code; got != http.StatusCreated {
		t.Fatalf("admin create status = %d, want 201", got)
	}
	if got := doJSON(admin, http.MethodPost, "/api/v1/users", adminToken, `{"discordId":"223456789012345678","role":"Screener"}`).Code; got != http.StatusForbidden {
		t.Fatalf("admin create Screener status = %d, want 403", got)
	}
	screener, screenerToken := buildAPIRouter(t, model.RoleScreener)
	if got := doJSON(screener, http.MethodPost, "/api/v1/users", screenerToken, body).Code; got != http.StatusForbidden {
		t.Fatalf("screener create status = %d, want 403", got)
	}
}

func TestPenaltyTypeBehaviorRoutes(t *testing.T) {
	router, token := buildAPIRouter(t, model.RoleAdmin)
	created := doJSON(router, http.MethodPost, "/api/v1/penalty-types", token, `{"name":"ฝากขัง","behavior":{"hasDuration":true,"requiresFine":true}}`)
	if created.Code != http.StatusCreated || !strings.Contains(created.Body.String(), `"requiresFine":true`) || !strings.Contains(created.Body.String(), `"countsAsYellowCard":false`) {
		t.Fatalf("create status = %d, body = %s", created.Code, created.Body.String())
	}
	var payload struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	patched := doJSON(router, http.MethodPatch, "/api/v1/penalty-types/"+payload.Data.ID, token, `{"behavior":{"countsAsYellowCard":true}}`)
	if patched.Code != http.StatusOK || !strings.Contains(patched.Body.String(), `"countsAsYellowCard":true`) || !strings.Contains(patched.Body.String(), `"requiresFine":false`) {
		t.Fatalf("patch status = %d, body = %s", patched.Code, patched.Body.String())
	}
	screener, screenerToken := buildAPIRouter(t, model.RoleScreener)
	if got := doJSON(screener, http.MethodPatch, "/api/v1/penalty-types/x", screenerToken, `{"behavior":{}}`).Code; got != http.StatusForbidden {
		t.Fatalf("screener patch status = %d, want 403", got)
	}
}

func TestMemberListFiltersByUnitAcrossLegacySpellings(t *testing.T) {
	engine, token, store := buildAPITestFixture(t, model.RoleAdmin)
	store.SeedMembers(
		model.PoliceMember{MemberID: "mem_a", PoliceID: "7001", Generation: 70, FullName: "A", Unit: "D.O.A"},
		model.PoliceMember{MemberID: "mem_b", PoliceID: "7002", Generation: 70, FullName: "B", Unit: "DOA"},
		model.PoliceMember{MemberID: "mem_c", PoliceID: "7003", Generation: 70, FullName: "C", Unit: "S.W.A.T"},
		model.PoliceMember{MemberID: "mem_d", PoliceID: "7004", Generation: 70, FullName: "D", Unit: "-"},
	)
	response := doJSON(engine, http.MethodGet, "/api/v1/members?unitFilter=DOA", token, "")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body)
	}
	body := response.Body.String()
	if !strings.Contains(body, `"policeId":"7001"`) || !strings.Contains(body, `"policeId":"7002"`) || strings.Contains(body, `"policeId":"7003"`) || strings.Contains(body, `"policeId":"7004"`) {
		t.Fatalf("unit filter returned the wrong members: %s", body)
	}
}

func TestClosingAnAccountEndsItsSessionAndKeepsItListed(t *testing.T) {
	engine, ownerToken, store := buildAPITestFixture(t, model.RoleOwner)
	admin := model.User{UserID: "usr_admin", DiscordID: "100000000000000001", DisplayName: "Admin A", Role: model.RoleAdmin}
	other := model.User{UserID: "usr_other", DiscordID: "100000000000000002", DisplayName: "Admin B", Role: model.RoleAdmin}
	store.SeedUsers(admin, other)
	adminToken := apiTestToken(t, admin)

	if got := doJSON(engine, http.MethodGet, "/api/v1/users", adminToken, "").Code; got != http.StatusOK {
		t.Fatalf("admin list status = %d", got)
	}
	// Only an Owner can close an account; the Admin's own request is refused.
	if got := doJSON(engine, http.MethodPost, "/api/v1/users/usr_other/deactivate", adminToken, "").Code; got != http.StatusForbidden {
		t.Fatalf("admin close status = %d, want 403", got)
	}
	if got := doJSON(engine, http.MethodPost, "/api/v1/users/usr_test/deactivate", ownerToken, "").Code; got != http.StatusForbidden {
		t.Fatalf("closing one's own Owner account = %d, want 403", got)
	}
	if got := doJSON(engine, http.MethodPost, "/api/v1/users/usr_missing/deactivate", ownerToken, "").Code; got != http.StatusNotFound {
		t.Fatalf("unknown account status = %d, want 404", got)
	}
	if got := doJSON(engine, http.MethodPost, "/api/v1/users/usr_admin/deactivate", ownerToken, "").Code; got != http.StatusOK {
		t.Fatalf("owner close status = %d, want 200", got)
	}

	// The closed account's token stops working at once, but the account stays in the list, marked closed.
	if got := doJSON(engine, http.MethodGet, "/api/v1/users", adminToken, "").Code; got != http.StatusUnauthorized {
		t.Fatalf("closed account token status = %d, want 401", got)
	}
	listing := doJSON(engine, http.MethodGet, "/api/v1/users", ownerToken, "").Body.String()
	if !strings.Contains(listing, `"id":"usr_admin"`) || !strings.Contains(listing, `"deactivatedAt"`) || strings.Count(listing, `"deactivatedAt"`) != 1 {
		t.Fatalf("listing = %s", listing)
	}
	audit := doJSON(engine, http.MethodGet, "/api/v1/audit-logs?page=1&limit=10", ownerToken, "").Body.String()
	if !strings.Contains(audit, "user.deactivated") {
		t.Fatalf("missing close audit: %s", audit)
	}

	// Reopen: default role Guest, then a second reopen conflicts; adding the Discord ID again also works for a closed one.
	reopened := doJSON(engine, http.MethodPost, "/api/v1/users/usr_admin/reactivate", ownerToken, "")
	if reopened.Code != http.StatusOK || !strings.Contains(reopened.Body.String(), `"role":"Guest"`) || strings.Contains(reopened.Body.String(), "deactivatedAt") {
		t.Fatalf("reopen = %d %s", reopened.Code, reopened.Body.String())
	}
	if got := doJSON(engine, http.MethodPost, "/api/v1/users/usr_admin/reactivate", ownerToken, `{"role":"Admin"}`).Code; got != http.StatusConflict {
		t.Fatalf("second reopen status = %d, want 409", got)
	}
	doJSON(engine, http.MethodPost, "/api/v1/users/usr_other/deactivate", ownerToken, "")
	again := doJSON(engine, http.MethodPost, "/api/v1/users", ownerToken, `{"discordId":"100000000000000002","role":"Screener"}`)
	if again.Code != http.StatusCreated || !strings.Contains(again.Body.String(), `"id":"usr_other"`) || !strings.Contains(again.Body.String(), `"role":"Screener"`) {
		t.Fatalf("re-add closed account = %d %s", again.Code, again.Body.String())
	}
}
