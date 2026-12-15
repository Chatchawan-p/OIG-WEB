package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oig-police/oig-web/internal/model"
)

func TestTemporaryPasswordHTTPRoute(t *testing.T) {
	const origin = "http://localhost:3000"
	const path = "/api/v1/users/usr_target/temporary-password"
	target := model.User{UserID: "usr_target", DiscordID: "42", DisplayName: "New Admin", PoliceID: "0042", Role: model.RoleAdmin}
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

	engine, ownerToken, store := buildAPITestFixture(t, model.RoleOwner)
	store.SeedUsers(target)
	if resp := call(engine, http.MethodPost, path, "", ownerToken, ""); resp.Code != http.StatusForbidden {
		t.Fatalf("without an Origin got %d: %s", resp.Code, resp.Body)
	}
	if resp := call(engine, http.MethodPost, path, origin, "", ""); resp.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous got %d: %s", resp.Code, resp.Body)
	}
	resp := call(engine, http.MethodPost, path, origin, ownerToken, "")
	if resp.Code != http.StatusOK || resp.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("issue got %d, headers=%v, body=%s", resp.Code, resp.Header(), resp.Body)
	}
	var issued struct {
		Data struct {
			Password  string `json:"password"`
			ExpiresAt string `json:"expiresAt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &issued); err != nil || len(issued.Data.Password) != 12 || issued.Data.ExpiresAt == "" {
		t.Fatalf("unexpected body %s (%v)", resp.Body, err)
	}

	login := call(engine, http.MethodPost, "/api/v1/auth/password/login", origin, "", `{"policeId":"0042","password":"`+issued.Data.Password+`"}`)
	if login.Code != http.StatusOK {
		t.Fatalf("login with the temporary password got %d: %s", login.Code, login.Body)
	}
	if !strings.Contains(login.Body.String(), `"passwordExpiresAt"`) {
		t.Fatalf("the signed-in user is not told the password is temporary: %s", login.Body)
	}
	if list := call(engine, http.MethodGet, "/api/v1/users", origin, ownerToken, ""); !strings.Contains(list.Body.String(), `"temporaryPasswordExpiresAt"`) {
		t.Fatalf("the Owner's user list does not show the temporary password: %s", list.Body)
	}

	adminEngine, adminToken, adminStore := buildAPITestFixture(t, model.RoleAdmin)
	adminStore.SeedUsers(target)
	if resp := call(adminEngine, http.MethodPost, path, origin, adminToken, ""); resp.Code != http.StatusForbidden {
		t.Fatalf("an Admin got %d: %s", resp.Code, resp.Body)
	}
}
