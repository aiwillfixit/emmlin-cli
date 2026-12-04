package cli

import (
	"context"
	"errors"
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
