//go:build loadtest

package loadtest_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadtestAgainstPublicAPI(t *testing.T) {
	if testing.Short() || os.Getenv("STREAMPASS_LOADTEST") != "1" {
		t.Skip("set STREAMPASS_LOADTEST=1 for an explicit load test")
	}
	base := os.Getenv("STREAMPASS_BASE_URL")
	if base == "" {
		t.Fatal("set STREAMPASS_BASE_URL to the intended test environment")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "run", "./scripts/loadtest",
		"-base", base, "-duration", "8s", "-rps", "20",
	)
	cmd.Dir = filepath.Join("..", "..", "..")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("load test failed: %v\n%s", err, out)
	}
}
