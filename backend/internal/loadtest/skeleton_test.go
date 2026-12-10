package loadtest_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadtestSourcesPresent(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	for _, rel := range []string{
		"scripts/loadtest/main.go",
		"scripts/loadtest/k6-public.js",
		"scripts/LoadTest.ps1",
	} {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("missing %s: %v", rel, err)
		}
		if len(strings.TrimSpace(string(data))) == 0 {
			t.Fatalf("%s empty", rel)
		}
	}
	main := string(mustRead(t, filepath.Join(root, "scripts/loadtest/main.go")))
	for _, needle := range []string{"/api/v1/rules", "/api/v1/regions", "p99", "BL-032"} {
		if !strings.Contains(main, needle) {
			t.Fatalf("loadtest main missing %q", needle)
		}
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
