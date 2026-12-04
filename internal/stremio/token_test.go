package stremio

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// With STREMIO_ENABLED=true and no token setting, the addon creates a token
// once, keeps it private in its data folder and reuses it after a restart.
func TestEnabledAddonCreatesAndKeepsItsToken(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", dir)
	t.Setenv("STREMIO_ENABLED", "true")
	t.Setenv("STREMIO_ADDON_TOKEN", "")
	if !Enabled() {
		t.Fatal("STREMIO_ENABLED=true should enable the addon")
	}
	first, err := token("ADDON_TOKEN", "addon-token")
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{48}$`).MatchString(first) {
		t.Fatalf("token = %q, %v", first, err)
	}
	info, err := os.Stat(filepath.Join(dir, "addon-token"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("token file = %v, %v", info, err)
	}
	again, err := token("ADDON_TOKEN", "addon-token")
	if err != nil || again != first {
		t.Fatalf("second read = %q, %v; want the saved token", again, err)
	}
	t.Setenv("STREMIO_ADDON_TOKEN", "set-by-the-owner-and-long-enough-0123456789")
	if own, _ := token("ADDON_TOKEN", "addon-token"); own != "set-by-the-owner-and-long-enough-0123456789" {
		t.Fatalf("the setting must win, got %q", own)
	}
}

func TestAddonStaysOffWithoutTokenOrSwitch(t *testing.T) {
	t.Setenv("STREMIO_ENABLED", "")
	t.Setenv("STREMIO_ADDON_TOKEN", "")
	if Enabled() {
		t.Fatal("the addon must be off by default")
	}
	if value, err := token("ADDON_TOKEN", "addon-token"); value != "" || err != nil {
		t.Fatalf("token without the switch = %q, %v", value, err)
	}
}

func TestPublicURLIsWrittenLikeACosmosRouteHost(t *testing.T) {
	for raw, want := range map[string]string{
		"https://stremio-Media-Manager.Example.COM/": "https://stremio-media-manager.example.com",
		"https://stremio-media_manager.example.com":  "https://stremio-media-manager.example.com",
		"https://stremio.example.com:8443/addon":     "https://stremio.example.com:8443/addon",
		"":                                           "",
	} {
		if got := normalizePublicURL(raw); got != want {
			t.Errorf("normalizePublicURL(%q) = %q, want %q", raw, got, want)
		}
	}
}
