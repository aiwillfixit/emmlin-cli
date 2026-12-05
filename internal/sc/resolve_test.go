package sc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeFakeBinary(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestResolveBinaryWithExplicitPathAndEnvOverride(t *testing.T) {
	tmp := t.TempDir()
	binA := makeFakeBinary(t, filepath.Join(tmp, "a"), "sc")
	binB := makeFakeBinary(t, filepath.Join(tmp, "b"), "sc")

	// Explicit sc_path works
	got, err := resolveBinaryWith("", binA, tmp)
	if err != nil || got != binA {
		t.Fatalf("expected %s, got %q err=%v", binA, got, err)
	}

	// EMMLIN_SC_PATH overrides sc_path
	got, err = resolveBinaryWith(binB, binA, tmp)
	if err != nil || got != binB {
		t.Fatalf("expected env override %s, got %q err=%v", binB, got, err)
	}

	// Missing explicit path returns ErrBinaryNotFound
	_, err = resolveBinaryWith("", filepath.Join(tmp, "does-not-exist", "sc"), tmp)
	if !errors.Is(err, ErrBinaryNotFound) {
		t.Fatalf("expected ErrBinaryNotFound for missing explicit path, got: %v", err)
	}

	// Missing env override returns ErrBinaryNotFound mentioning EMMLIN_SC_PATH
	_, err = resolveBinaryWith(filepath.Join(tmp, "missing-env", "sc"), binA, tmp)
	if !errors.Is(err, ErrBinaryNotFound) || !strings.Contains(err.Error(), "EMMLIN_SC_PATH") {
		t.Fatalf("expected ErrBinaryNotFound mentioning EMMLIN_SC_PATH, got: %v", err)
	}
}

func TestResolveBinaryFallsBackToHomeLocalBin(t *testing.T) {
	tmp := t.TempDir()
	localBin := makeFakeBinary(t, filepath.Join(tmp, ".local", "bin"), "sc-custom-test-bin")

	// Empty PATH forces fallback lookup into ~/.local/bin
	t.Setenv("PATH", "")
	got, err := resolveBinaryWith("", "sc-custom-test-bin", tmp)
	if err != nil || got != localBin {
		t.Fatalf("expected fallback %s, got %q err=%v", localBin, got, err)
	}

	// Non-existent bare name returns actionable ErrBinaryNotFound
	_, err = resolveBinaryWith("", "definitely-not-installed-sc-xyz", tmp)
	if !errors.Is(err, ErrBinaryNotFound) {
		t.Fatalf("expected ErrBinaryNotFound, got: %v", err)
	}
	if !strings.Contains(err.Error(), "sc_path") {
		t.Fatalf("expected hint about sc_path, got: %v", err)
	}
}

func TestClassifySCErrorDistinguishesAuthAndMacLocked(t *testing.T) {
	authErr := classifySCError([]string{"whoami"}, "Not logged in. Please run `sc login` first.", errors.New("exit status 1"))
	if !errors.Is(authErr, ErrNotLoggedIn) {
		t.Fatalf("expected ErrNotLoggedIn, got: %v", authErr)
	}
	if !strings.Contains(authErr.Error(), "sc login --local-read-only") {
		t.Fatalf("expected read-only login hint, got: %v", authErr)
	}

	lockErr := classifySCError([]string{"whoami"}, "Mac is locked — Secure Enclave unavailable", errors.New("exit status 1"))
	if !errors.Is(lockErr, ErrMacLocked) {
		t.Fatalf("expected ErrMacLocked, got: %v", lockErr)
	}
}
