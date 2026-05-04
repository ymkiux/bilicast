package backend

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFFmpegSidecarMigration(t *testing.T) {
	dir := t.TempDir()
	legacyDir := filepath.Join(dir, "resources")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(legacyDir, "ffmpeg.exe")
	if err := os.WriteFile(legacy, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := ensureFFmpegSidecar(dir, "ffmpeg.exe", []string{legacy}); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "ffmpeg.exe")
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "legacy" {
		t.Fatalf("dst=%q", string(raw))
	}

	if err := os.WriteFile(dst, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureFFmpegSidecar(dir, "ffmpeg.exe", []string{legacy}); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "new" {
		t.Fatalf("dst=%q", string(raw))
	}
}
