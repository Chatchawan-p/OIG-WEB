package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func setValidEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "test")
	t.Setenv("APP_PORT", "8081")
	t.Setenv("MONGO_URI", "mongodb://localhost:27017")
	t.Setenv("MONGO_DATABASE", "oig_test")
	t.Setenv("JWT_SECRET", "01234567890123456789012345678901")
	t.Setenv("JWT_EXPIRATION", "30m")
	t.Setenv("DISCORD_CLIENT_ID", "client-id")
	t.Setenv("DISCORD_CLIENT_SECRET", "client-secret")
	t.Setenv("DISCORD_REDIRECT_URI", "http://localhost:8081/api/v1/auth/discord/callback")
	t.Setenv("CORS_ALLOWED_ORIGINS", "http://localhost:3000, http://localhost:5173")
	t.Setenv("SWAGGER_ENABLED", "true")
}

func TestLoadValidConfiguration(t *testing.T) {
	setValidEnvironment(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.AppPort != "8081" || cfg.JWTExpiration != 30*time.Minute || !cfg.SwaggerEnabled {
		t.Fatalf("Load() returned unexpected config: %#v", cfg)
	}
	if len(cfg.CORSAllowedOrigins) != 2 {
		t.Fatalf("expected 2 CORS origins, got %d", len(cfg.CORSAllowedOrigins))
	}
}

func TestAllowShortTestPasswords(t *testing.T) {
	for _, tc := range []struct {
		environment, database string
		want                  bool
	}{
		{"test", "oig_test", true},
		{"development", "oig_test", true},
		{"development", "oig_dev", false},
		{"production", "oig_test", false},
		{"staging", "oig_test", false},
	} {
		t.Run(tc.environment+"/"+tc.database, func(t *testing.T) {
			cfg := Config{AppEnv: tc.environment, MongoDatabase: tc.database}
			if got := cfg.AllowShortTestPasswords(); got != tc.want {
				t.Fatalf("AllowShortTestPasswords() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestLoadRejectsUnsafeConfiguration(t *testing.T) {
	setValidEnvironment(t)
	t.Setenv("JWT_SECRET", "short")
	t.Setenv("CORS_ALLOWED_ORIGINS", "*")

	_, err := Load()
	if err == nil {
		t.Fatal("Load() expected an error")
	}
	if !strings.Contains(err.Error(), "JWT_SECRET") || !strings.Contains(err.Error(), "wildcard") {
		t.Fatalf("Load() error = %v", err)
	}
}

func TestLoadRejectsExampleSecrets(t *testing.T) {
	setValidEnvironment(t)
	t.Setenv("JWT_SECRET", "replace-with-a-random-secret-at-least-32-characters")
	t.Setenv("DISCORD_CLIENT_SECRET", "replace-with-discord-client-secret")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Fatalf("Load() error = %v, want placeholder error", err)
	}
}

func TestLoadNormalizesLocalEnv(t *testing.T) {
	setValidEnvironment(t)
	t.Setenv("APP_ENV", "local")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.AppEnv != "development" {
		t.Fatalf("expected AppEnv to be normalized to development, got %q", cfg.AppEnv)
	}
}

func TestLoadEnvFilesPrecedence(t *testing.T) {
	dir := t.TempDir()
	envLocal := dir + "/.env.local"
	envDefault := dir + "/.env"

	if err := os.WriteFile(envDefault, []byte("TEST_VAR_A=default_a\nTEST_VAR_B=default_b\nTEST_VAR_C=default_c\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(envLocal, []byte("TEST_VAR_B=local_b\nTEST_VAR_C=local_c\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Explicit process environment variable must take highest precedence
	t.Setenv("TEST_VAR_C", "process_c")

	if err := LoadEnvFiles(envLocal, envDefault); err != nil {
		t.Fatalf("LoadEnvFiles() error = %v", err)
	}

	// TEST_VAR_A was only in .env -> should be default_a
	if got := os.Getenv("TEST_VAR_A"); got != "default_a" {
		t.Fatalf("expected TEST_VAR_A=default_a, got %q", got)
	}
	// TEST_VAR_B was in .env.local and .env -> .env.local must win over .env
	if got := os.Getenv("TEST_VAR_B"); got != "local_b" {
		t.Fatalf("expected TEST_VAR_B=local_b, got %q", got)
	}
	// TEST_VAR_C was in process env, .env.local, and .env -> process env must win
	if got := os.Getenv("TEST_VAR_C"); got != "process_c" {
		t.Fatalf("expected TEST_VAR_C=process_c, got %q", got)
	}
}

func TestAuditRetentionDays(t *testing.T) {
	cases := []struct {
		value string
		want  int
		ok    bool
	}{
		{"", 365, true}, {"0", 0, true}, {"30", 30, true}, {"3650", 3650, true},
		{"29", 0, false}, {"3651", 0, false}, {"-1", 0, false}, {"abc", 0, false}, {"1.5", 0, false},
	}
	for _, tt := range cases {
		t.Run(tt.value, func(t *testing.T) {
			setValidEnvironment(t)
			if tt.value != "" {
				t.Setenv("AUDIT_RETENTION_DAYS", tt.value)
			}
			cfg, err := Load()
			if tt.ok && (err != nil || cfg.AuditRetentionDays != tt.want) {
				t.Fatalf("Load() = %d, %v; want %d", cfg.AuditRetentionDays, err, tt.want)
			}
			if !tt.ok && (err == nil || !strings.Contains(err.Error(), "AUDIT_RETENTION_DAYS")) {
				t.Fatalf("expected an AUDIT_RETENTION_DAYS error, got %v", err)
			}
		})
	}
}

func TestGoogleDriveSettingsAreAllOrNothing(t *testing.T) {
	setValidEnvironment(t)
	cfg, err := Load()
	if err != nil || cfg.DriveEnabled() {
		t.Fatalf("no Drive settings must load with the local disk, got enabled=%v err=%v", cfg.DriveEnabled(), err)
	}

	t.Setenv("GOOGLE_DRIVE_FOLDER_ID", "folder-id-123")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GOOGLE_DRIVE") {
		t.Fatalf("a partial Drive setup must be rejected, got %v", err)
	}

	t.Setenv("GOOGLE_DRIVE_CLIENT_ID", "id")
	t.Setenv("GOOGLE_DRIVE_CLIENT_SECRET", "secret")
	t.Setenv("GOOGLE_DRIVE_REFRESH_TOKEN", "token")
	cfg, err = Load()
	if err != nil || !cfg.DriveEnabled() {
		t.Fatalf("a full Drive setup must enable Drive, got enabled=%v err=%v", cfg.DriveEnabled(), err)
	}
}
