package router

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oig-police/oig-web/internal/model"
)

var routerPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52}

func penaltyForm(t *testing.T, images int) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for key, value := range map[string]string{"policeId": "P-001", "actionTypeIds": "PT001", "reason": "Reason", "durationType": "permanent"} {
		_ = form.WriteField(key, value)
	}
	for i := 0; i < images; i++ {
		part, err := form.CreateFormFile("evidence", "proof.png")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write(routerPNG)
	}
	_ = form.Close()
	return &body, form.FormDataContentType()
}

func TestPenaltyAcceptsSeveralEvidenceImagesOverHTTP(t *testing.T) {
	engine, token, store := buildAPITestFixture(t, model.RoleOwner)
	store.SeedPenaltyTypes(model.PenaltyType{TypeID: "pty_1", LegacyID: "PT001", Name: "ตักเตือน"})
	send := func(method, path string, body *bytes.Buffer, contentType string) *httptest.ResponseRecorder {
		var reader *bytes.Reader
		if body != nil {
			reader = bytes.NewReader(body.Bytes())
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", "http://localhost:3000")
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		return res
	}

	body, contentType := penaltyForm(t, 11)
	if res := send(http.MethodPost, "/api/v1/penalties", body, contentType); res.Code != http.StatusBadRequest {
		t.Fatalf("eleven images got %d: %s", res.Code, res.Body)
	}
	body, contentType = penaltyForm(t, 0)
	if res := send(http.MethodPost, "/api/v1/penalties", body, contentType); res.Code != http.StatusBadRequest {
		t.Fatalf("no image got %d: %s", res.Code, res.Body)
	}

	body, contentType = penaltyForm(t, 3)
	if res := send(http.MethodPost, "/api/v1/penalties", body, contentType); res.Code != http.StatusCreated {
		t.Fatalf("three images got %d: %s", res.Code, res.Body)
	}
	res := send(http.MethodGet, "/api/v1/members/mem_1/penalties", nil, "")
	var listed struct {
		Data []struct {
			Evidence []struct{ ID, URL string } `json:"evidence"`
			URL      string                     `json:"evidenceUrl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &listed); err != nil || len(listed.Data) != 1 || len(listed.Data[0].Evidence) != 3 {
		t.Fatalf("listing got %d: %s", res.Code, res.Body)
	}
	if listed.Data[0].URL != listed.Data[0].Evidence[0].URL {
		t.Fatalf("evidenceUrl must repeat the first image, got %q", listed.Data[0].URL)
	}
	for _, image := range listed.Data[0].Evidence {
		got := send(http.MethodGet, image.URL, nil, "")
		if got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), routerPNG) || !strings.HasPrefix(got.Header().Get("Content-Type"), "image/png") {
			t.Fatalf("image %s got %d %q", image.URL, got.Code, got.Header().Get("Content-Type"))
		}
	}
}

func TestAnnouncementAcceptsUploadedImagesAlongsideLinksOverHTTP(t *testing.T) {
	engine, token, _ := buildAPITestFixture(t, model.RoleOwner)
	send := func(method, path string, body *bytes.Buffer, contentType string) *httptest.ResponseRecorder {
		reader := bytes.NewReader(nil)
		if body != nil {
			reader = bytes.NewReader(body.Bytes())
		}
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", "http://localhost:3000")
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		return res
	}
	announcementForm := func(files int, links ...string) (*bytes.Buffer, string) {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		_ = form.WriteField("title", "News")
		_ = form.WriteField("content", "Details")
		for _, link := range links {
			_ = form.WriteField("imageUrls", link)
		}
		for i := 0; i < files; i++ {
			part, _ := form.CreateFormFile("images", "pic.png")
			_, _ = part.Write(routerPNG)
		}
		_ = form.Close()
		return &body, form.FormDataContentType()
	}

	body, contentType := announcementForm(11)
	if res := send(http.MethodPost, "/api/v1/announcements", body, contentType); res.Code != http.StatusBadRequest {
		t.Fatalf("eleven files got %d: %s", res.Code, res.Body)
	}
	body, contentType = announcementForm(2, "https://example.com/a.png")
	res := send(http.MethodPost, "/api/v1/announcements", body, contentType)
	var created struct {
		Data struct {
			ImageURLs []string `json:"imageUrls"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil || res.Code != http.StatusCreated || len(created.Data.ImageURLs) != 3 {
		t.Fatalf("multipart create got %d: %s", res.Code, res.Body)
	}
	if !strings.HasPrefix(created.Data.ImageURLs[0], "/api/v1/announcement-images/") || created.Data.ImageURLs[2] != "https://example.com/a.png" {
		t.Fatalf("uploaded images must come first, then links: %v", created.Data.ImageURLs)
	}
	got := send(http.MethodGet, created.Data.ImageURLs[1], nil, "")
	if got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), routerPNG) {
		t.Fatalf("image got %d", got.Code)
	}

	// The JSON form that existing clients use keeps working.
	plain := bytes.NewBufferString(`{"title":"Plain","imageUrls":["https://example.com/b.png"]}`)
	if res := send(http.MethodPost, "/api/v1/announcements", plain, "application/json"); res.Code != http.StatusCreated {
		t.Fatalf("JSON create got %d: %s", res.Code, res.Body)
	}
}
