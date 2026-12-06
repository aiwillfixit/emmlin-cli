package config

import (
	"path/filepath"
	"testing"
)

func TestDefaultServerURLIsProduction(t *testing.T) {
	if got := Default().ServerURL; got != "https://app.emmlin.com" {
		t.Fatalf("expected default server https://app.emmlin.com, got %q", got)
	}
}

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

func TestDisplayPathRedactsHomeDir(t *testing.T) {
	home := filepath.Join(string(filepath.Separator), "Users", "alice")
	inHome := filepath.Join(home, ".config", "emmlin", "config.yaml")
	want := filepath.Join("~", ".config", "emmlin", "config.yaml")
	if got := displayPathWithHome(inHome, home); got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
	if got := displayPathWithHome(home, home); got != "~" {
		t.Fatalf("expected ~, got %q", got)
	}
	// Sibling user directory with same prefix must NOT be rewritten
	sibling := filepath.Join(string(filepath.Separator), "Users", "alice2", ".config")
	if got := displayPathWithHome(sibling, home); got != sibling {
		t.Fatalf("expected sibling path unchanged %q, got %q", sibling, got)
	}
	outside := filepath.Join(string(filepath.Separator), "opt", "homebrew", "bin", "sc")
	if got := displayPathWithHome(outside, home); got != outside {
		t.Fatalf("expected outside path unchanged %q, got %q", outside, got)
	}
}
