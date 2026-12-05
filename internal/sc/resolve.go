package sc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

var (
	// ErrBinaryNotFound indicates the Scalable CLI (`sc`) binary could not be located.
	ErrBinaryNotFound = errors.New("sc binary not found")
	// ErrNotLoggedIn indicates `sc` is installed, but has no active/valid Scalable session.
	ErrNotLoggedIn = errors.New("sc session not logged in")
	// ErrMacLocked indicates macOS Secure Enclave / Keychain is locked while screen is locked.
	ErrMacLocked = errors.New("mac locked")
)

func expandTilde(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

func fallbackBinaryCandidates(name, homeDir string) []string {
	var dirs []string
	if runtime.GOOS == "windows" {
		if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
			dirs = append(dirs, filepath.Join(localAppData, "Programs", "sc"))
		}
		if homeDir != "" {
			dirs = append(dirs,
				filepath.Join(homeDir, ".local", "bin"),
				filepath.Join(homeDir, "go", "bin"),
				filepath.Join(homeDir, "bin"),
			)
		}
	} else {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
		if homeDir != "" {
			dirs = append(dirs,
				filepath.Join(homeDir, ".local", "bin"),
				filepath.Join(homeDir, "bin"),
				filepath.Join(homeDir, "go", "bin"),
				filepath.Join(homeDir, ".cargo", "bin"),
			)
		}
		dirs = append(dirs, "/usr/bin")
	}

	candidates := make([]string, 0, len(dirs))
	for _, d := range dirs {
		candidates = append(candidates, filepath.Join(d, name))
		if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
			candidates = append(candidates, filepath.Join(d, name+".exe"))
		}
	}
	return candidates
}

// ResolveBinary finds the Scalable CLI (`sc`) executable in order:
// 1. EMMLIN_SC_PATH environment variable (if set)
// 2. configured path (sc_path from config.yaml; defaults to "sc")
// 3. PATH lookup via exec.LookPath
// 4. Common install locations (/opt/homebrew/bin, /usr/local/bin, ~/.local/bin, ~/go/bin, ...)
func ResolveBinary(configured string) (string, error) {
	homeDir, _ := os.UserHomeDir()
	return resolveBinaryWith(os.Getenv("EMMLIN_SC_PATH"), configured, homeDir)
}

func resolveBinaryWith(envOverride, configured, homeDir string) (string, error) {
	if raw := expandTilde(envOverride); raw != "" {
		if strings.ContainsAny(raw, `/\`) || filepath.IsAbs(raw) {
			if isExecutableFile(raw) {
				return raw, nil
			}
			return "", fmt.Errorf(
				"%w: EMMLIN_SC_PATH=%q does not point to an executable file (install sc or fix EMMLIN_SC_PATH)",
				ErrBinaryNotFound,
				envOverride,
			)
		}
		if found, err := exec.LookPath(raw); err == nil {
			return found, nil
		}
		return "", fmt.Errorf(
			"%w: EMMLIN_SC_PATH=%q was not found in PATH",
			ErrBinaryNotFound,
			envOverride,
		)
	}

	target := expandTilde(configured)
	if target == "" {
		target = "sc"
	}

	// Explicit path (absolute or relative with separator): verify directly
	if strings.ContainsAny(target, `/\`) || filepath.IsAbs(target) {
		if isExecutableFile(target) {
			return target, nil
		}
		return "", fmt.Errorf(
			"%w: configured sc_path %q does not exist or is not executable (check sc_path in ~/.config/emmlin/config.yaml or set EMMLIN_SC_PATH)",
			ErrBinaryNotFound,
			configured,
		)
	}

	// 1. Standard PATH lookup
	if found, err := exec.LookPath(target); err == nil {
		return found, nil
	}

	// 2. Fallback common install directories (Homebrew, ~/.local/bin, Go, Cargo, ...)
	for _, candidate := range fallbackBinaryCandidates(target, homeDir) {
		if isExecutableFile(candidate) {
			return candidate, nil
		}
	}

	return "", fmt.Errorf(
		"%w: Scalable CLI (%s) was not found in PATH or standard locations. "+
			"Install it via `brew install scalablecapital/tap/sc` (https://github.com/ScalableCapital/scalable-cli), "+
			"or set `sc_path` in ~/.config/emmlin/config.yaml (or EMMLIN_SC_PATH)",
		ErrBinaryNotFound,
		target,
	)
}

func classifySCError(args []string, msg string, runErr error) error {
	if errors.Is(runErr, exec.ErrNotFound) || errors.Is(runErr, os.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrBinaryNotFound, msg)
	}
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "mac is locked") || strings.Contains(lower, "secure enclave") {
		return fmt.Errorf("%w: sc %s: %s", ErrMacLocked, strings.Join(args, " "), msg)
	}
	authHints := []string{
		"not logged in",
		"not authenticated",
		"unauthenticated",
		"unauthorized",
		"login required",
		"no active session",
		"no session",
		"session expired",
		"token expired",
		"invalid token",
		"run `sc login",
		"run sc login",
		"401",
	}
	for _, h := range authHints {
		if strings.Contains(lower, h) {
			return fmt.Errorf(
				"%w: sc %s: %s (run `sc login --local-read-only`)",
				ErrNotLoggedIn,
				strings.Join(args, " "),
				msg,
			)
		}
	}
	return fmt.Errorf("sc %s: %s", strings.Join(args, " "), msg)
}
