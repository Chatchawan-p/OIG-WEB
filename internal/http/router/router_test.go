package router

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/oig-police/oig-web/internal/config"
)

type checkerStub struct{}

func (checkerStub) Ping(context.Context) error { return nil }

func testConfig(swagger bool) config.Config {
	return config.Config{
		AppEnv:             "test",
		CORSAllowedOrigins: []string{"https://app.example.com"},
		SwaggerEnabled:     swagger,
	}
}

func TestRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tests := []struct {
		name    string
		swagger bool
		path    string
		want    int
	}{
		{name: "health", path: "/health", want: http.StatusOK},
		{name: "missing route", path: "/api/v1/not-implemented", want: http.StatusNotFound},
		{name: "swagger disabled", path: "/swagger/index.html", want: http.StatusNotFound},
		{name: "swagger enabled", swagger: true, path: "/swagger/index.html", want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, tt.path, nil)
			New(testConfig(tt.swagger), log, checkerStub{}).ServeHTTP(recorder, request)
			if recorder.Code != tt.want {
				t.Fatalf("status = %d, want %d; body = %s", recorder.Code, tt.want, recorder.Body.String())
			}
		})
	}
}

func TestUserManualRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	serve := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		New(testConfig(false), log, checkerStub{}).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		return recorder
	}

	// Without the built files the routes are plain 404s.
	t.Chdir(t.TempDir())
	if got := serve("/manual").Code; got != http.StatusNotFound {
		t.Fatalf("missing manual returned %d", got)
	}

	if err := os.MkdirAll("manual", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("manual/index.html", []byte("<h1>manual</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("manual/OIG-user-manual.pdf", []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if recorder := serve("/manual"); recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "manual") {
		t.Fatalf("manual page = %d %s", recorder.Code, recorder.Body.String())
	}
	if got := serve("/manual").Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("manual must be revalidated after a deploy, Cache-Control = %q", got)
	}
	if recorder := serve("/manual/OIG-user-manual.pdf"); recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("manual pdf = %d %s", recorder.Code, recorder.Header().Get("Content-Type"))
	}
	if got := serve("/manual/other.txt").Code; got != http.StatusNotFound {
		t.Fatalf("only the two fixed files may be served, got %d", got)
	}

	// The privacy policy is public (no sign-in) and is a plain 404 until the file exists.
	if got := serve("/privacy").Code; got != http.StatusNotFound {
		t.Fatalf("missing privacy page returned %d", got)
	}
	if err := os.WriteFile("privacy.html", []byte("<h1>privacy</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if recorder := serve("/privacy"); recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "privacy") || recorder.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("privacy page = %d %q", recorder.Code, recorder.Header().Get("Cache-Control"))
	}
}
