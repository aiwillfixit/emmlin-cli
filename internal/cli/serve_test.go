package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadSyncEventStreamTriggersOnlyOnSyncNow(t *testing.T) {
	stream := strings.Join([]string{
		": ping",
		"",
		"event: connected",
		`data: {"heartbeat_sec":25}`,
		"",
		"event: exec_command",
		`data: {"cmd":"rm -rf /"}`,
		"",
		"event: sync_now",
		`data: {"request_id":"req-1"}`,
		"",
		": keepalive",
		"",
		"event: unknown",
		"data: ignored",
		"",
		"event: sync_now",
		`data: {"request_id":"req-2"}`,
		"",
		"event: fetch_candles",
		`data: {"isin":"US31188V1008"}`,
		"",
		"event: fetch_candles",
		`data: {"isin":"US31188V1008; rm -rf /"}`,
		"",
		"",
	}, "\n")

	triggers := 0
	var fetched []string
	err := readSyncEventStream(context.Background(), strings.NewReader(stream), func() {
		triggers++
	}, func(isin string) {
		fetched = append(fetched, isin)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if triggers != 2 {
		t.Fatalf("expected exactly 2 sync_now triggers (all other events ignored), got %d", triggers)
	}
	if len(fetched) != 1 || fetched[0] != "US31188V1008" {
		t.Fatalf("expected only valid ISIN US31188V1008, got %v", fetched)
	}
}

func TestShouldRunScheduledSyncHandlesSleepAndMacLockedRetry(t *testing.T) {
	lastOK := time.Date(2026, 12, 3, 17, 51, 0, 0, time.UTC)
	interval := 2 * time.Hour

	// 1h after last success -> do not run
	if shouldRunScheduledSync(lastOK.Add(time.Hour), lastOK, time.Time{}, interval, 5*time.Minute) {
		t.Fatal("should not run before interval elapses")
	}

	// Next morning after overnight sleep (14h later), failed 1 min ago because Mac was locked -> wait for 2m backoff
	morning := lastOK.Add(14 * time.Hour)
	if shouldRunScheduledSync(morning, lastOK, morning.Add(-1*time.Minute), interval, lockedRetryBackoff) {
		t.Fatal("should respect 2m locked retry backoff")
	}

	// 3 min after locked failure -> should immediately catch up once unlocked
	if !shouldRunScheduledSync(morning, lastOK, morning.Add(-3*time.Minute), interval, lockedRetryBackoff) {
		t.Fatal("should catch up immediately after overnight sleep and retry backoff")
	}

	if !isMacLockedError(errors.New("sc whoami: The Mac is locked, so the Secure Enclave signing key cannot be used.")) {
		t.Fatal("expected Mac locked error to be detected")
	}
}

func TestAcquireServeLock(t *testing.T) {
	dirA := t.TempDir()
	cfgA := filepath.Join(dirA, "config.yaml")
	dirB := t.TempDir()
	cfgB := filepath.Join(dirB, "config.yaml")

	lockA, err := acquireServeLock(cfgA)
	if err != nil {
		t.Fatalf("first acquireServeLock failed: %v", err)
	}
	raw, err := os.ReadFile(serveLockPath(cfgA))
	if err != nil {
		t.Fatalf("failed to read lock file: %v", err)
	}
	wantPID := os.Getpid()
	if got := parseServeLockPID(raw); got != wantPID {
		t.Fatalf("expected lock pid %d, got %d (raw=%q)", wantPID, got, string(raw))
	}

	if second, err := acquireServeLock(cfgA); err == nil {
		second.Release()
		t.Fatal("expected second acquireServeLock on same config dir to fail")
	} else if !strings.Contains(err.Error(), "already running") || !strings.Contains(err.Error(), fmt.Sprintf("pid %d", wantPID)) {
		t.Fatalf("unexpected error from second lock attempt: %v", err)
	}

	// Separate config dir (e.g. EMMLIN_CONFIG for dev vs prod) may run in parallel.
	lockB, err := acquireServeLock(cfgB)
	if err != nil {
		t.Fatalf("parallel lock on different config dir failed: %v", err)
	}
	lockB.Release()

	lockA.Release()

	lockA2, err := acquireServeLock(cfgA)
	if err != nil {
		t.Fatalf("re-acquiring lock after Release failed: %v", err)
	}
	lockA2.Release()
}
