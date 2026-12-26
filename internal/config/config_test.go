package config

import (
	"os"
	"strings"
	"testing"

	"github.com/joho/godotenv"
)

// Copying .env.example is the first step of every installation. The parser takes a
// note behind an empty value for the value itself, so notes have lines of their own.
func TestExampleFileWorksAsItIs(t *testing.T) {
	text, err := os.ReadFile("../../.env.example")
	if err != nil {
		t.Fatal(err)
	}
	values, err := godotenv.Unmarshal(string(text))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for key, value := range values {
		if strings.Contains(value, "#") {
			t.Errorf("%s = %q", key, value)
		}
		t.Setenv(key, value)
	}
	cfg, err := Load()
	if err != nil || cfg.IsPublic() || cfg.RedisURL != "" || cfg.VNPayTmnCode != "" || cfg.MoMoEndpoint != "" {
		t.Errorf("the example gives %+v, %v", cfg, err)
	}
}

func TestBrokenFileIsReported(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("APP_SECRET\n???"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Error("a broken .env was ignored")
	}
}

func TestPublicSitesNeedTheirOwnSecret(t *testing.T) {
	t.Chdir(t.TempDir()) // no .env file
	for _, c := range []struct {
		env, base, secret string
		public, ok        bool
	}{
		{"development", "http://localhost:8080", "", false, true},
		{"development", "http://127.0.0.1:8080", "", false, true},
		{"development", "http://[::1]:8080", "", false, true},
		{"development", "https://demo.tunnel.example", "", true, false},
		{"development", "https://demo.tunnel.example", DevSecret, true, false},
		{"development", "https://localhost.tunnel.example", "", true, false},
		{"development", "http://192.168.1.20:8080", "", true, false},
		{"development", "https://demo.tunnel.example", strings.Repeat("k", 32), true, true},
		{"production", "http://localhost:8080", "", true, false},
		{"production", "https://gotreon.example", "short", true, false},
		{"production", "https://gotreon.example", strings.Repeat("k", 32), true, true},
		{"production", "http://gotreon.example", strings.Repeat("k", 32), true, false}, // login cookies would travel unprotected
		{"production", "http://localhost:8080", strings.Repeat("k", 32), true, true},
	} {
		t.Setenv("APP_ENV", c.env)
		t.Setenv("APP_BASE_URL", c.base)
		t.Setenv("APP_SECRET", c.secret)
		cfg, err := Load()
		if cfg.IsPublic() != c.public || (err == nil) != c.ok {
			t.Errorf("%s %s secret %q: public = %v, err = %v", c.env, c.base, c.secret, cfg.IsPublic(), err)
		}
	}
}
