package config

import (
	"path/filepath"
	"testing"
)

func TestDefaultPathRespectsEmmlinConfigEnv(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "config.dev.yaml")
	t.Setenv("EMMLIN_CONFIG", custom)
	got, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath failed: %v", err)
	}
	if got != custom {
		t.Fatalf("expected %q, got %q", custom, got)
	}
}
