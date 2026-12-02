package router

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/oig-police/oig-web/internal/dto"
	"github.com/oig-police/oig-web/internal/model"
)

func TestOwnerCanAdjustOperationalRolePermissions(t *testing.T) {
	engine, ownerToken, store := buildAPITestFixture(t, model.RoleOwner)
	admin := model.User{UserID: "usr_admin", Role: model.RoleAdmin}
	screener := model.User{UserID: "usr_screener", Role: model.RoleScreener}
	guest := model.User{UserID: "usr_guest", Role: model.RoleGuest}
	store.SeedUsers(admin, screener, guest)
	adminToken, screenerToken, guestToken := apiTestToken(t, admin), apiTestToken(t, screener), apiTestToken(t, guest)

	const settings = "/api/v1/role-permissions"
	const adminSettings = settings + "/Admin"
	const members = "/api/v1/members"
	const announcements = "/api/v1/announcements"
	const grants = `{"revision":0,"permissions":["announcements:write","penalties:read"]}`
	call := func(method, path, token, body string, want int) string {
		t.Helper()
		response := doJSON(engine, method, path, token, body)
		if response.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.Code, want, response.Body)
		}
		return response.Body.String()
	}

	call(http.MethodGet, settings, guestToken, "", http.StatusForbidden)
	call(http.MethodGet, settings, screenerToken, "", http.StatusForbidden)
	initial := call(http.MethodGet, settings, adminToken, "", http.StatusOK)
	var listing struct{ Data []dto.RolePermissions }
	if err := json.Unmarshal([]byte(initial), &listing); err != nil || len(listing.Data) != 3 {
		t.Fatalf("unexpected permissions listing: %s", initial)
	}
	for _, role := range listing.Data {
		for _, item := range role.Permissions {
			if role.Role == "Guest" && item.Enabled {
				t.Fatalf("Guest must start without grants: %+v", item)
			}
			if !item.Editable {
				t.Fatalf("every grant must be editable: %s %+v", role.Role, item)
			}
		}
	}
	call(http.MethodPatch, adminSettings, adminToken, grants, http.StatusForbidden)
	call(http.MethodPatch, adminSettings, screenerToken, grants, http.StatusForbidden)
	call(http.MethodPatch, settings+"/Owner", ownerToken, grants, http.StatusForbidden)
	call(http.MethodPatch, adminSettings, ownerToken, `{"revision":0,"permissions":["unknown:grant"]}`, http.StatusBadRequest)
	call(http.MethodPatch, adminSettings, ownerToken, `{"permissions":[]}`, http.StatusBadRequest)
	call(http.MethodGet, members, adminToken, "", http.StatusOK)
	call(http.MethodPost, announcements, adminToken, `{"title":"Test"}`, http.StatusForbidden)

	penalty := model.Penalty{PenaltyID: "pen_test", MemberID: "mem_1", PoliceID: "P-001", LegacyEvidenceURL: "https://example.test/evidence"}
	if _, err := store.CreatePenaltyWithAudit(context.Background(), penalty, model.AuditLog{}, apiTestNow); err != nil {
		t.Fatal(err)
	}
	call(http.MethodPatch, adminSettings, ownerToken, grants, http.StatusOK)
	call(http.MethodGet, members, adminToken, "", http.StatusForbidden)
	call(http.MethodGet, members, screenerToken, "", http.StatusOK)
	call(http.MethodPost, announcements, adminToken, `{"title":"Test"}`, http.StatusCreated)
	body := call(http.MethodGet, "/api/v1/penalties/pen_test", adminToken, "", http.StatusOK)
	if strings.Contains(body, "example.test/evidence") {
		t.Fatalf("response exposed legacy evidence: %s", body)
	}
	body = call(http.MethodGet, "/api/v1/auth/me", adminToken, "", http.StatusOK)
	if !strings.Contains(body, "announcements:write") || strings.Contains(body, "members:read") {
		t.Fatalf("unexpected effective session grants: %s", body)
	}

	call(http.MethodPatch, adminSettings, ownerToken, grants, http.StatusConflict)
	call(http.MethodPatch, adminSettings, ownerToken, `{"revision":1,"permissions":[]}`, http.StatusOK)
	call(http.MethodPost, announcements, adminToken, `{"title":"Test"}`, http.StatusForbidden)

	call(http.MethodPatch, settings+"/Screener", ownerToken, `{"revision":0,"permissions":[]}`, http.StatusOK)
	call(http.MethodGet, members, screenerToken, "", http.StatusForbidden)
	call(http.MethodGet, "/api/v1/users", screenerToken, "", http.StatusForbidden)
	call(http.MethodPost, "/api/v1/users", screenerToken, `{"discordId":"123456789123456789","role":"Admin"}`, http.StatusForbidden)

	// User-management grants are editable but never bypass the role hierarchy.
	call(http.MethodPatch, settings+"/Screener", ownerToken, `{"revision":1,"permissions":["users:read","users:roles:write"]}`, http.StatusOK)
	call(http.MethodGet, "/api/v1/users", screenerToken, "", http.StatusOK)
	call(http.MethodPost, "/api/v1/users", screenerToken, `{"discordId":"123456789123456789","role":"Admin"}`, http.StatusForbidden)
	call(http.MethodPost, "/api/v1/users", adminToken, `{"discordId":"123456789123456781","role":"Guest"}`, http.StatusForbidden)
	call(http.MethodPatch, adminSettings, ownerToken, `{"revision":2,"permissions":["users:roles:write"]}`, http.StatusOK)
	call(http.MethodPost, "/api/v1/users", adminToken, `{"discordId":"123456789123456789","role":"Admin"}`, http.StatusCreated)
	call(http.MethodPost, "/api/v1/users", adminToken, `{"discordId":"123456789123456780","role":"Screener"}`, http.StatusForbidden)

	// Guest starts suspended but Owner can now grant it individual permissions.
	call(http.MethodGet, members, guestToken, "", http.StatusForbidden)
	call(http.MethodPatch, settings+"/Guest", ownerToken, `{"revision":0,"permissions":["members:read"]}`, http.StatusOK)
	call(http.MethodGet, members, guestToken, "", http.StatusOK)
	call(http.MethodPost, announcements, guestToken, `{"title":"Test"}`, http.StatusForbidden)

	audit := call(http.MethodGet, "/api/v1/audit-logs?page=1&limit=50", ownerToken, "", http.StatusOK)
	if strings.Count(audit, "role.permissions_changed") != 6 || !strings.Contains(audit, `"actorId":"usr_test"`) {
		t.Fatalf("unexpected audit results: %s", audit)
	}
}

func TestOwnerPatchesRolePermissionsWithOnlyTheChanges(t *testing.T) {
	engine, ownerToken, store := buildAPITestFixture(t, model.RoleOwner)
	admin := model.User{UserID: "usr_admin", Role: model.RoleAdmin}
	store.SeedUsers(admin)
	adminToken := apiTestToken(t, admin)
	const path = "/api/v1/role-permissions/Admin"

	patch := func(token, body string, want int) string {
		t.Helper()
		response := doJSON(engine, http.MethodPatch, path, token, body)
		if response.Code != want {
			t.Fatalf("PATCH %s returned %d, want %d: %s", body, response.Code, want, response.Body)
		}
		return response.Body.String()
	}
	enabled := func(body string) []string {
		t.Helper()
		var parsed struct {
			Data struct {
				Revision    int64
				Permissions []struct {
					ID      string
					Enabled bool
				}
			}
		}
		if err := json.Unmarshal([]byte(body), &parsed); err != nil {
			t.Fatal(err)
		}
		var on []string
		for _, item := range parsed.Data.Permissions {
			if item.Enabled {
				on = append(on, item.ID)
			}
		}
		return on
	}
	has := func(list []string, id string) bool {
		for _, item := range list {
			if item == id {
				return true
			}
		}
		return false
	}

	patch(adminToken, `{"revision":0,"revoke":["members:read"]}`, http.StatusForbidden)
	patch(ownerToken, `{"revision":0}`, http.StatusBadRequest)
	patch(ownerToken, `{"revision":0,"permissions":["members:read"],"grant":["penalties:read"]}`, http.StatusBadRequest)

	// Admin starts with members:read; revoke only that and grant one other, leaving the rest alone.
	start := enabled(patch(ownerToken, `{"revision":0,"grant":["announcements:write"]}`, http.StatusOK))
	if !has(start, "announcements:write") || !has(start, "members:read") {
		t.Fatalf("grant should add without disturbing the rest: %v", start)
	}
	after := enabled(patch(ownerToken, `{"revision":1,"revoke":["members:read"]}`, http.StatusOK))
	if has(after, "members:read") || !has(after, "announcements:write") || len(after) != len(start)-1 {
		t.Fatalf("revoke should remove exactly one grant: before=%v after=%v", start, after)
	}

	patch(ownerToken, `{"revision":0,"grant":["members:read"]}`, http.StatusConflict)
	patch(ownerToken, `{"revision":2,"grant":["unknown:grant"]}`, http.StatusBadRequest)
	patch(ownerToken, `{"revision":2,"grant":["members:read"],"revoke":["members:read"]}`, http.StatusBadRequest)
	// Granting what is already on changes nothing and keeps the revision.
	body := patch(ownerToken, `{"revision":2,"grant":["announcements:write"]}`, http.StatusOK)
	if !strings.Contains(body, `"revision":2`) {
		t.Fatalf("no-op patch changed the revision: %s", body)
	}
}

func TestRoleChangeKeepsTheTargetSignedInWithTheNewRole(t *testing.T) {
	engine, ownerToken, store := buildAPITestFixture(t, model.RoleOwner)
	screener := model.User{UserID: "usr_screener", Role: model.RoleScreener}
	store.SeedUsers(screener)
	screenerToken := apiTestToken(t, screener)

	call := func(method, path, token, body string, want int) string {
		t.Helper()
		response := doJSON(engine, method, path, token, body)
		if response.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.Code, want, response.Body)
		}
		return response.Body.String()
	}
	call(http.MethodGet, "/api/v1/auth/me", screenerToken, "", http.StatusOK)
	call(http.MethodPatch, "/api/v1/users/usr_screener/role", ownerToken, `{"role":"Guest"}`, http.StatusOK)
	// Same token, no new sign-in: the session survives and the stored role now applies.
	body := call(http.MethodGet, "/api/v1/auth/me", screenerToken, "", http.StatusOK)
	if !strings.Contains(body, `"role":"Guest"`) {
		t.Fatalf("session did not pick up the new role: %s", body)
	}
	call(http.MethodGet, "/api/v1/members", screenerToken, "", http.StatusForbidden)
	call(http.MethodPatch, "/api/v1/users/usr_screener/role", ownerToken, `{"role":"Admin"}`, http.StatusOK)
	call(http.MethodGet, "/api/v1/members", screenerToken, "", http.StatusOK)
}
