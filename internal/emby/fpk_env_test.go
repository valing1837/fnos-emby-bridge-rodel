package emby

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCloud302EnabledFromConfigDir(t *testing.T) {
	if _, err := os.Stat("/data/cloud-302"); err == nil {
		t.Skip("host has /data/cloud-302; skip deterministic config-dir test")
	}
	t.Setenv("CLOUD_302", "")
	dir := t.TempDir()
	t.Setenv("CONFIG_PATH", filepath.Join(dir, "bridge-config.json"))

	if cloud302Enabled() {
		t.Fatal("expected cloud302Enabled to be false without cloud-302 file")
	}
	if err := os.WriteFile(filepath.Join(dir, "cloud-302"), []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	if !cloud302Enabled() {
		t.Fatal("expected cloud302Enabled to be true with <config dir>/cloud-302")
	}
}

func TestDetectStreamDebugPathFromConfigDir(t *testing.T) {
	if _, err := os.Stat("/data"); err == nil {
		t.Skip("host has /data; skip fpk fallback test")
	}
	t.Setenv("BRIDGE_DEBUG_LOG", "")
	dir := t.TempDir()
	t.Setenv("CONFIG_PATH", filepath.Join(dir, "bridge-config.json"))
	got := detectStreamDebugPath()
	want := filepath.Join(dir, "bridge-debug.log")
	if got != want {
		t.Fatalf("detectStreamDebugPath() = %q, want %q", got, want)
	}
}
