package backend

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func TestRepoVersionSync(t *testing.T) {
	root := repoRootFromCaller(t)

	macos := filepath.Join(root, "macos", "Sources", "BiliCastCore", "Version.swift")
	versionFromMacOS, err := parseMacOSVersion(macos)
	if err != nil {
		t.Fatal(err)
	}
	if versionFromMacOS != Version {
		t.Fatalf("backend version=%q macos version=%q", Version, versionFromMacOS)
	}

	windowsVersionPath := filepath.Join(root, "windows", "VERSION")
	versionFromWindows, err := readTrimmed(windowsVersionPath)
	if err != nil {
		t.Fatal(err)
	}
	if versionFromWindows != versionFromMacOS {
		t.Fatalf("windows version=%q macos version=%q", versionFromWindows, versionFromMacOS)
	}
}

func repoRootFromCaller(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(file)
	for range 10 {
		if exists(filepath.Join(dir, "macos", "Package.swift")) &&
			exists(filepath.Join(dir, "windows", "VERSION")) &&
			exists(filepath.Join(dir, "crossplatform", "go.mod")) {
			return dir
		}
		next := filepath.Dir(dir)
		if next == dir {
			break
		}
		dir = next
	}
	t.Fatal("repo root not found")
	return ""
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func parseMacOSVersion(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	re := regexp.MustCompile(`(?m)^\s*public\s+static\s+let\s+version\s*=\s*"([^"]+)"\s*$`)
	m := re.FindStringSubmatch(string(raw))
	if len(m) != 2 {
		return "", os.ErrNotExist
	}
	return strings.TrimSpace(m[1]), nil
}

func readTrimmed(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}
