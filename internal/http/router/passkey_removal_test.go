package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oig-police/oig-web/internal/model"
)

func TestPasskeyRemovalHTTPRoutes(t *testing.T) {
	const origin = "http://localhost:3000"
	call := func(engine http.Handler, method, path, origin, token, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		request.Header.Set("Content-Type", "application/json")
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		return recorder
	}

	t.Run("Owner resets another user's Passkey", func(t *testing.T) {
		engine, ownerToken, store := buildAPITestFixture(t, model.RoleOwner)
		store.SeedUsers(model.User{UserID: "usr_target", DiscordID: "42", DisplayName: "New Admin", PoliceID: "0042", Role: model.RoleAdmin, Passkey: []byte("credential")})
		const path = "/api/v1/users/usr_target/passkey"
		if list := call(engine, http.MethodGet, "/api/v1/users", origin, ownerToken, ""); !strings.Contains(list.Body.String(), `"hasPasskey":true`) {
			t.Fatalf("the Owner's list does not show the Passkey: %s", list.Body)
		}
		if resp := call(engine, http.MethodDelete, path, "", ownerToken, ""); resp.Code != http.StatusForbidden {
			t.Fatalf("without an Origin got %d: %s", resp.Code, resp.Body)
		}
		if resp := call(engine, http.MethodDelete, path, origin, ownerToken, ""); resp.Code != http.StatusOK {
			t.Fatalf("reset got %d: %s", resp.Code, resp.Body)
		}
		if len(store.Users["usr_target"].Passkey) != 0 {
			t.Fatal("the Passkey is still stored")
		}
		if resp := call(engine, http.MethodDelete, path, origin, ownerToken, ""); resp.Code != http.StatusNotFound {
			t.Fatalf("second reset got %d: %s", resp.Code, resp.Body)
		}
	})

	t.Run("an Admin cannot reset", func(t *testing.T) {
		engine, adminToken, store := buildAPITestFixture(t, model.RoleAdmin)
		store.SeedUsers(model.User{UserID: "usr_target", PoliceID: "0042", Role: model.RoleAdmin, Passkey: []byte("credential")})
		if resp := call(engine, http.MethodDelete, "/api/v1/users/usr_target/passkey", origin, adminToken, ""); resp.Code != http.StatusForbidden {
			t.Fatalf("got %d: %s", resp.Code, resp.Body)
		}
	})

	t.Run("a user removes their own Passkey", func(t *testing.T) {
		engine, token, store := buildAPITestFixture(t, model.RoleAdmin)
		store.SeedUsers(model.User{UserID: "usr_test", DiscordID: "discord_test", DisplayName: "Tester", PoliceID: "0099", Role: model.RoleAdmin, Passkey: []byte("credential")})
		const path = "/api/v1/auth/passkey/remove"
		if resp := call(engine, http.MethodPost, path, "", token, ""); resp.Code != http.StatusForbidden {
			t.Fatalf("without an Origin got %d: %s", resp.Code, resp.Body)
		}
		resp := call(engine, http.MethodPost, path, origin, token, "")
		if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"hasPasskey":false`) || resp.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("removal got %d, headers=%v, body=%s", resp.Code, resp.Header(), resp.Body)
		}
		if len(resp.Result().Cookies()) == 0 {
			t.Fatal("the refreshed session cookie was not set")
		}
		if len(store.Users["usr_test"].Passkey) != 0 {
			t.Fatal("the Passkey is still stored")
		}
		if again := call(engine, http.MethodPost, path, origin, token, ""); again.Code != http.StatusUnauthorized {
			t.Fatalf("the old session still works after the removal: %d", again.Code)
		}
	})
}
