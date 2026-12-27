package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
)

type serveLock struct {
	file *os.File
	path string
}

func serveLockPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "serve.lock")
}

func parseServeLockPID(raw []byte) int {
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "pid=") {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "pid=")))
		if err == nil && pid > 0 {
			return pid
		}
	}
	return 0
}

// acquireServeLock enforces a single running `emmlin serve` instance per config directory
// using a kernel-managed file lock (auto-released on process exit or crash).
func acquireServeLock(configPath string) (*serveLock, error) {
	lockPath := serveLockPath(configPath)
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, fmt.Errorf("create lock directory: %w", err)
	}

	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open serve lock %s: %w", config.DisplayPath(lockPath), err)
	}

	locked, err := tryLockFile(f)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock %s: %w", config.DisplayPath(lockPath), err)
	}
	if !locked {
		raw, _ := os.ReadFile(lockPath)
		_ = f.Close()
		pid := parseServeLockPID(raw)
		if pid > 0 {
			return nil, fmt.Errorf("emmlin serve is already running (pid %d, lock %s) — stop the existing instance or check 'emmlin autostart status'", pid, config.DisplayPath(lockPath))
		}
		return nil, fmt.Errorf("emmlin serve is already running (lock %s) — stop the existing instance or check 'emmlin autostart status'", config.DisplayPath(lockPath))
	}

	_ = f.Truncate(0)
	_, _ = f.Seek(0, 0)
	_, _ = fmt.Fprintf(f, "pid=%d\nstarted_at=%s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
	_ = f.Sync()

	return &serveLock{file: f, path: lockPath}, nil
}

// Release unlocks and closes the lock file without deleting it to avoid flock unlink races.
func (l *serveLock) Release() {
	if l == nil || l.file == nil {
		return
	}
	_ = l.file.Truncate(0)
	_ = unlockFile(l.file)
	_ = l.file.Close()
	l.file = nil
}
