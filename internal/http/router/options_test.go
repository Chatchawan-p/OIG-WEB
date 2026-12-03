package router

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/oig-police/oig-web/internal/model"
)

func TestOwnerManagesFormOptionLists(t *testing.T) {
	engine, ownerToken, store := buildAPITestFixture(t, model.RoleOwner)
	admin := model.User{UserID: "usr_admin", Role: model.RoleAdmin}
	guest := model.User{UserID: "usr_guest", Role: model.RoleGuest}
	store.SeedUsers(admin, guest)
	adminToken, guestToken := apiTestToken(t, admin), apiTestToken(t, guest)

	call := func(method, path, token, body string, want int) string {
		t.Helper()
		response := doJSON(engine, method, path, token, body)
		if response.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.Code, want, response.Body)
		}
		return response.Body.String()
	}
	const units = "/api/v1/options/unit"

	call(http.MethodGet, "/api/v1/options", guestToken, "", http.StatusForbidden)
	listing := call(http.MethodGet, "/api/v1/options", adminToken, "", http.StatusOK)
	var parsed struct {
		Data []struct {
			Kind     string
			Revision int64
			Items    []struct{ Name string }
		}
	}
	if err := json.Unmarshal([]byte(listing), &parsed); err != nil || len(parsed.Data) != 7 {
		t.Fatalf("unexpected listing: %s", listing)
	}
	for _, list := range parsed.Data {
		// The employment status list holds only the extras the Owner adds, so it starts empty.
		if list.Revision != 0 || (len(list.Items) == 0 && list.Kind != "employmentStatus") {
			t.Fatalf("%s should start with its defaults: %+v", list.Kind, list)
		}
	}

	call(http.MethodPatch, units, adminToken, `{"revision":0,"items":[{"name":"DOA"}]}`, http.StatusForbidden)
	call(http.MethodPatch, "/api/v1/options/unknown", ownerToken, `{"revision":0,"items":[{"name":"A"}]}`, http.StatusNotFound)
	call(http.MethodPatch, units, ownerToken, `{"items":[{"name":"A"}]}`, http.StatusBadRequest)
	call(http.MethodPatch, units, ownerToken, `{"revision":0,"items":[{"name":"A"},{"name":"a"}]}`, http.StatusBadRequest)
	call(http.MethodPatch, units, ownerToken, `{"revision":0,"items":[{"name":"-"}]}`, http.StatusBadRequest)
	call(http.MethodPatch, units, ownerToken, `{"revision":0,"items":[{"name":"  "}]}`, http.StatusBadRequest)

	saved := call(http.MethodPatch, units, ownerToken, `{"revision":0,"items":[{"name":"  K-9 "},{"name":"DOA"}]}`, http.StatusOK)
	if !strings.Contains(saved, `"items":[{"name":"K-9"},{"name":"DOA"}]`) || !strings.Contains(saved, `"revision":1`) {
		t.Fatalf("unexpected saved list: %s", saved)
	}
	call(http.MethodPatch, units, ownerToken, `{"revision":0,"items":[{"name":"X"}]}`, http.StatusConflict)
	if again := call(http.MethodGet, "/api/v1/options", adminToken, "", http.StatusOK); !strings.Contains(again, `"items":[{"name":"K-9"},{"name":"DOA"}]`) {
		t.Fatalf("admin does not see the saved list: %s", again)
	}

	// Images: a tiny real PNG is accepted and returned; other content is refused.
	const png = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="
	withImage := call(http.MethodPatch, units, ownerToken, `{"revision":1,"items":[{"name":"K-9","image":"`+png+`"}]}`, http.StatusOK)
	if !strings.Contains(withImage, png) {
		t.Fatalf("saved image missing from the response: %s", withImage)
	}
	call(http.MethodPatch, units, ownerToken, `{"revision":2,"items":[{"name":"K-9","image":"data:image/svg+xml;base64,PHN2Zz48L3N2Zz4="}]}`, http.StatusBadRequest)
	call(http.MethodPatch, units, ownerToken, `{"revision":2,"items":[{"name":"K-9","image":"data:image/png;base64,AAAA"}]}`, http.StatusBadRequest)
	call(http.MethodPatch, units, ownerToken, `{"revision":2,"items":[{"name":"K-9","image":"https://example.test/a.png"}]}`, http.StatusBadRequest)
	call(http.MethodPatch, units, ownerToken, `{"revision":2,"items":[{"name":"K-9","image":"data:image/png;base64,!!!"}]}`, http.StatusBadRequest)
	call(http.MethodPatch, units, ownerToken, `{"revision":2,"items":[]}`, http.StatusOK)

	// The department list also drives the roster filter.
	call(http.MethodPatch, "/api/v1/options/department", ownerToken, `{"revision":0,"items":[{"name":"กองใหม่"}]}`, http.StatusOK)
	if departments := call(http.MethodGet, "/api/v1/metadata/departments", adminToken, "", http.StatusOK); !strings.Contains(departments, "กองใหม่") || strings.Contains(departments, "กองบินตำรวจ") {
		t.Fatalf("departments ignore the saved list: %s", departments)
	}

	// Generation ranges must be ones the roster filter accepts.
	const ranges = "/api/v1/options/generationRange"
	for _, bad := range []string{"abc", "0-5", "50-10", "1 - 50", "-5", "5-", "1-2-3", "0+"} {
		call(http.MethodPatch, ranges, ownerToken, `{"revision":0,"items":[{"name":"`+bad+`"}]}`, http.StatusBadRequest)
	}
	call(http.MethodPatch, ranges, ownerToken, `{"revision":0,"items":[{"name":"1-100"},{"name":"101+"},{"name":"7"}]}`, http.StatusOK)

	audit := call(http.MethodGet, "/api/v1/audit-logs?page=1&limit=50", ownerToken, "", http.StatusOK)
	if strings.Count(audit, "options.changed") != 5 {
		t.Fatalf("unexpected audit results: %s", audit)
	}
}

func TestOwnerPatchesOptionListWithOnlyTheChanges(t *testing.T) {
	engine, ownerToken, store := buildAPITestFixture(t, model.RoleOwner)
	admin := model.User{UserID: "usr_admin", Role: model.RoleAdmin}
	store.SeedUsers(admin)
	adminToken := apiTestToken(t, admin)
	const units = "/api/v1/options/unit"
	const png = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

	call := func(token, body string, want int) string {
		t.Helper()
		response := doJSON(engine, http.MethodPatch, units, token, body)
		if response.Code != want {
			t.Fatalf("PATCH %s returned %d, want %d: %s", body, response.Code, want, response.Body)
		}
		return response.Body.String()
	}
	names := func(body string) []string {
		t.Helper()
		var parsed struct {
			Data struct {
				Revision int64
				Items    []struct{ Name, Image string }
			}
		}
		if err := json.Unmarshal([]byte(body), &parsed); err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(parsed.Data.Items))
		for _, item := range parsed.Data.Items {
			entry := item.Name
			if item.Image != "" {
				entry += "+img"
			}
			out = append(out, entry)
		}
		return out
	}
	expect := func(body string, want ...string) {
		t.Helper()
		if got := strings.Join(names(body), "|"); got != strings.Join(want, "|") {
			t.Fatalf("list = %s, want %s", got, strings.Join(want, "|"))
		}
	}

	call(adminToken, `{"revision":0,"add":[{"name":"X"}]}`, http.StatusForbidden)
	call(ownerToken, `{"revision":0}`, http.StatusBadRequest)
	call(ownerToken, `{"revision":0,"items":[{"name":"A"}],"add":[{"name":"B"}]}`, http.StatusBadRequest)
	call(ownerToken, `{"revision":0,"items":[{"name":"A"},{"name":"B"},{"name":"C"}]}`, http.StatusOK)

	// Add only: nothing else is sent, everything else stays.
	expect(call(ownerToken, `{"revision":1,"add":[{"name":"D"}]}`, http.StatusOK), "A", "B", "C", "D")
	// Image on one entry only.
	expect(call(ownerToken, `{"revision":2,"update":[{"name":"B","image":"`+png+`"}]}`, http.StatusOK), "A", "B+img", "C", "D")
	// Renaming keeps the stored image because the update omits it.
	expect(call(ownerToken, `{"revision":3,"update":[{"name":"b","newName":"B2"}]}`, http.StatusOK), "A", "B2+img", "C", "D")
	// An empty image removes it; remove deletes a name.
	expect(call(ownerToken, `{"revision":4,"update":[{"name":"B2","image":""}],"remove":["C"]}`, http.StatusOK), "A", "B2", "D")
	// Order is the complete final order.
	expect(call(ownerToken, `{"revision":5,"order":["D","A","B2"]}`, http.StatusOK), "D", "A", "B2")
	expect(call(ownerToken, `{"revision":6,"add":[{"name":"E"}],"order":["E","D","A","B2"]}`, http.StatusOK), "E", "D", "A", "B2")

	// Mistakes: stale revision, unknown names, bad order, duplicates, bad image.
	call(ownerToken, `{"revision":1,"add":[{"name":"F"}]}`, http.StatusConflict)
	call(ownerToken, `{"revision":7,"remove":["nope"]}`, http.StatusBadRequest)
	call(ownerToken, `{"revision":7,"update":[{"name":"nope","newName":"X"}]}`, http.StatusBadRequest)
	call(ownerToken, `{"revision":7,"order":["E","D"]}`, http.StatusBadRequest)
	call(ownerToken, `{"revision":7,"order":["E","E","A","B2"]}`, http.StatusBadRequest)
	call(ownerToken, `{"revision":7,"add":[{"name":"a"}]}`, http.StatusBadRequest)
	call(ownerToken, `{"revision":7,"update":[{"name":"A","image":"data:image/png;base64,AAAA"}]}`, http.StatusBadRequest)
	// Unchanged result is accepted without bumping the revision.
	body := call(ownerToken, `{"revision":7,"order":["E","D","A","B2"]}`, http.StatusOK)
	if !strings.Contains(body, `"revision":7`) {
		t.Fatalf("no-op patch changed the revision: %s", body)
	}
}

func TestOptionPatchSwapsNamesAgainstTheOriginalList(t *testing.T) {
	engine, ownerToken, _ := buildAPITestFixture(t, model.RoleOwner)
	const units = "/api/v1/options/unit"
	patch := func(body string, want int) string {
		t.Helper()
		response := doJSON(engine, http.MethodPatch, units, ownerToken, body)
		if response.Code != want {
			t.Fatalf("PATCH %s returned %d, want %d: %s", body, response.Code, want, response.Body)
		}
		return response.Body.String()
	}
	patch(`{"revision":0,"items":[{"name":"A"},{"name":"B"}]}`, http.StatusOK)
	body := patch(`{"revision":1,"update":[{"name":"A","newName":"B"},{"name":"B","newName":"A"}]}`, http.StatusOK)
	if !strings.Contains(body, `"items":[{"name":"B"},{"name":"A"}]`) {
		t.Fatalf("swap did not resolve against the original names: %s", body)
	}
	patch(`{"revision":2,"update":[{"name":"A","image":""},{"name":"a","newName":"Z"}]}`, http.StatusBadRequest)
}

func TestOwnerAddsEmploymentStatusesAndInUseOnesAreProtected(t *testing.T) {
	engine, ownerToken, store := buildAPITestFixture(t, model.RoleOwner)
	call := func(method, path, body string, want int) string {
		t.Helper()
		response := doJSON(engine, method, path, ownerToken, body)
		if response.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.Code, want, response.Body)
		}
		return response.Body.String()
	}
	const statuses = "/api/v1/options/employmentStatus"

	// Built-in statuses cannot be added again.
	for _, builtIn := range []string{"รับราชการ", "พักราชการ", "ปลดราชการ"} {
		call(http.MethodPatch, statuses, `{"revision":0,"add":[{"name":"`+builtIn+`"}]}`, http.StatusBadRequest)
	}
	saved := call(http.MethodPatch, statuses, `{"revision":0,"add":[{"name":"ลาออก","ends":true},{"name":"ฝึกงาน"}]}`, http.StatusOK)
	if !strings.Contains(saved, `{"name":"ลาออก","ends":true}`) || !strings.Contains(saved, `{"name":"ฝึกงาน"}`) {
		t.Fatalf("unexpected saved statuses: %s", saved)
	}

	// A member can be given an added status over the API, and the status cannot then be removed.
	store.SeedMembers(model.PoliceMember{MemberID: "mem_x", PoliceID: "670009", Generation: 67, FullName: "Officer", EmploymentStatus: model.EmploymentActive})
	call(http.MethodPatch, "/api/v1/members/mem_x/status", `{"employmentStatus":"ลาออก"}`, http.StatusOK)
	call(http.MethodPatch, "/api/v1/members/mem_x/status", `{"employmentStatus":"ไม่มีอยู่จริง"}`, http.StatusBadRequest)
	refused := call(http.MethodPatch, statuses, `{"revision":1,"remove":["ลาออก"]}`, http.StatusBadRequest)
	if !strings.Contains(refused, "still used by 1 member") {
		t.Fatalf("the refusal does not say why: %s", refused)
	}
	call(http.MethodPatch, statuses, `{"revision":1,"remove":["ฝึกงาน"]}`, http.StatusOK)
}
