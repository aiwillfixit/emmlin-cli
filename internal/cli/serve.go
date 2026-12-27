package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/httpclient"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
	"github.com/aiwillfixit/emmlin-cli/internal/syncer"
)

const (
	defaultRemoteCooldown = 5 * time.Minute
	minRemoteCooldown     = 1 * time.Minute
	scheduleCheckTick     = 1 * time.Minute
	lockedRetryBackoff    = 2 * time.Minute
	errorRetryBackoff     = 5 * time.Minute
	sseIdleTimeout        = 90 * time.Second
	sessionProbeFreshness = 15 * time.Minute
)

// shouldRunScheduledSync checks against wall-clock time (stripping Go's monotonic clock,
// which pauses during macOS/Linux sleep) so wake-from-sleep catch-up works reliably.
func shouldRunScheduledSync(now, lastSuccess, lastAttempt time.Time, interval, retryBackoff time.Duration) bool {
	wallNow := now.UTC().Round(0)
	if !lastSuccess.IsZero() && wallNow.Sub(lastSuccess.UTC().Round(0)) < interval {
		return false
	}
	if !lastAttempt.IsZero() && wallNow.Sub(lastAttempt.UTC().Round(0)) < retryBackoff {
		return false
	}
	return true
}

func isMacLockedError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, sc.ErrMacLocked) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "mac is locked") || strings.Contains(msg, "secure enclave")
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	live := fs.Bool("live", false, "Opt-in: keep an outbound read-only SSE stream open so the web UI 'Sync now' button can trigger a sync")
	intervalFlag := fs.String("interval", "", "Periodic sync interval (default from config or 2h; min 30m)")
	cooldownFlag := fs.Duration("cooldown", defaultRemoteCooldown, "Minimum cooldown between remote sync triggers (min 1m)")
	noInitial := fs.Bool("no-initial-sync", false, "Skip the immediate sync on startup")
	if err := fs.Parse(args); err != nil {
		return err
	}

	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}

	lock, err := acquireServeLock(path)
	if err != nil {
		return err
	}
	defer lock.Release()

	rawInterval := cfg.SyncInterval
	if strings.TrimSpace(*intervalFlag) != "" {
		rawInterval = *intervalFlag
	}
	interval, clamped := resolveSyncInterval(rawInterval)
	if clamped {
		fmt.Fprintf(os.Stderr, "sync_interval %q is too aggressive for Scalable rate limits; clamping to %s\n", rawInterval, interval)
	}

	cooldown := *cooldownFlag
	if cooldown < minRemoteCooldown {
		cooldown = minRemoteCooldown
	}

	client := sc.New(cfg.SCPath)
	if *live {
		fmt.Printf("emmlin serve --live: sync every %s + outbound SSE stream (cooldown %s) → %s\n", interval, cooldown, cfg.ServerURL)
	} else {
		fmt.Printf("emmlin serve: sync every %s → %s\n", interval, cfg.ServerURL)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Check wall-clock time every minute instead of relying on a multi-hour monotonic
	// ticker (which pauses during macOS/Linux laptop sleep and misses overnight catch-ups).
	checkTicker := time.NewTicker(scheduleCheckTick)
	defer checkTicker.Stop()

	var lastSync time.Time
	if cfg.LastSyncAt != nil {
		lastSync = cfg.LastSyncAt.UTC().Round(0)
	}
	var lastAttempt time.Time
	retryBackoff := errorRetryBackoff

	// Last known Scalable session, so a live reconnect can refresh the web UI
	// without calling `sc whoami` again.
	var lastProbe time.Time
	var lastCode, lastMessage string
	var lastReport time.Time
	var reportPending bool

	postStatus := func(ok bool, code, message string, force bool) {
		if !force && !reportPending && code == lastCode && message == lastMessage && !lastReport.IsZero() && time.Since(lastReport) < time.Minute {
			return
		}
		if err := syncer.ReportSyncResult(cfg, ok, code, message); err != nil {
			fmt.Fprintf(os.Stderr, "%s could not report sync status: %v\n", time.Now().Format(time.RFC3339), err)
			lastCode, lastMessage = code, message
			reportPending = true
			return
		}
		reportPending = false
		lastCode, lastMessage, lastReport = code, message, time.Now()
	}

	doSync := func(reason string) {
		lastAttempt = time.Now().UTC().Round(0)
		result, err := syncer.Run(cfg, client)
		if err != nil {
			if isMacLockedError(err) || errors.Is(err, sc.ErrRefreshRetryable) || errors.Is(err, sc.ErrBackendGraphQL) {
				retryBackoff = lockedRetryBackoff
			} else {
				retryBackoff = errorRetryBackoff
			}
			if !errors.Is(err, syncer.ErrServerTokenInvalid) {
				lastProbe = time.Now()
			}
			code, message := syncer.DescribeSyncError(err)
			postStatus(false, code, message, true)
			fmt.Fprintf(os.Stderr, "%s sync failed (%s): %v\n", time.Now().Format(time.RFC3339), reason, err)
			return
		}
		now := time.Now().UTC().Round(0)
		lastSync = now
		lastProbe = now
		lastCode, lastMessage = "ok", ""
		reportPending = false
		retryBackoff = errorRetryBackoff
		cfg.LastSyncAt = &now
		_ = cfg.Save(path)
		fmt.Printf("%s synced (%s) holdings=%d tx=%d uploaded=%v\n",
			now.Format(time.RFC3339), reason, result.Holdings, result.Transactions, result.Uploaded)
	}

	remoteTrigger := make(chan struct{}, 1)
	candleTrigger := make(chan string, 4)
	sessionCheck := make(chan struct{}, 1)
	if *live {
		if strings.TrimSpace(cfg.ServerURL) == "" || strings.TrimSpace(cfg.APIToken) == "" {
			return fmt.Errorf("--live requires server_url and api_token in config (run `emmlin login` first)")
		}
		serverURL, err := httpclient.ValidateServerURL(cfg.ServerURL)
		if err != nil {
			return err
		}
		deviceName := defaultDeviceName()
		go listenLiveSyncEvents(ctx, serverURL, cfg.APIToken, deviceName, remoteTrigger, candleTrigger, func() {
			select {
			case sessionCheck <- struct{}{}:
			default:
			}
		})
	}

	if !*noInitial {
		doSync("startup")
	}

	for {
		select {
		case <-checkTicker.C:
			if reportPending && lastCode != "" {
				postStatus(lastCode == "ok", lastCode, lastMessage, true)
			}
			if shouldRunScheduledSync(time.Now(), lastSync, lastAttempt, interval, retryBackoff) {
				doSync("scheduled")
			}
		case <-remoteTrigger:
			nowWall := time.Now().UTC().Round(0)
			if !lastSync.IsZero() && nowWall.Sub(lastSync) < cooldown {
				wait := (cooldown - nowWall.Sub(lastSync)).Round(time.Second)
				msg := fmt.Sprintf("rate limit: local sync cooldown active (%s remaining)", wait)
				fmt.Fprintf(os.Stderr, "%s ignoring remote sync trigger (%s)\n",
					time.Now().Format(time.RFC3339), msg)
				postStatus(false, "sync_failed", msg, true)
				continue
			}
			doSync("remote")
		case <-sessionCheck:
			if reportPending && lastCode != "" {
				postStatus(lastCode == "ok", lastCode, lastMessage, true)
				continue
			}
			stale := lastProbe.IsZero() || time.Since(lastProbe) > sessionProbeFreshness
			if stale {
				_, err := client.Identity()
				lastProbe = time.Now()
				code, message := syncer.DescribeSyncError(err)
				postStatus(err == nil, code, message, false)
				continue
			}
			if lastCode != "" && lastCode != "ok" {
				postStatus(false, lastCode, lastMessage, false)
			}
		case isin := <-candleTrigger:
			stored, err := syncer.FetchCandlesForISIN(cfg, client, isin)
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s on-demand candles failed (%s): %v\n",
					time.Now().Format(time.RFC3339), isin, err)
				continue
			}
			fmt.Printf("%s uploaded %d candlestick series (%s)\n",
				time.Now().Format(time.RFC3339), stored, isin)
		case <-ctx.Done():
			fmt.Println("shutting down")
			return nil
		}
	}
}

func defaultDeviceName() string {
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		return "emmlin-cli"
	}
	return strings.TrimSpace(host)
}

// listenLiveSyncEvents keeps a unidirectional outbound HTTPS SSE stream open to the Emmlin server.
// Security invariant: the client ONLY reacts to `event: sync_now` and `event: fetch_candles`
// (strictly validated 12-char alphanumeric ISIN) and ignores all other events/data.
func listenLiveSyncEvents(ctx context.Context, serverURL, apiToken, deviceName string, triggerCh chan<- struct{}, candleCh chan<- string, onConnected func()) {
	httpClient := httpclient.NewStream()
	streamURL := fmt.Sprintf("%s/v1/sync/events?device=%s&version=%s",
		strings.TrimRight(serverURL, "/"),
		url.QueryEscape(deviceName),
		url.QueryEscape(Version),
	)

	backoff := 3 * time.Second
	const maxBackoff = 2 * time.Minute

	for {
		if ctx.Err() != nil {
			return
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s live stream request error: %v\n", time.Now().Format(time.RFC3339), err)
			return
		}
		req.Header.Set("Authorization", "Bearer "+apiToken)
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Cache-Control", "no-cache")

		resp, err := httpClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			fmt.Fprintf(os.Stderr, "%s live stream connect failed: %v (retrying in %s)\n",
				time.Now().Format(time.RFC3339), err, backoff)
			if !sleepContext(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}

		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			_ = resp.Body.Close()
			fmt.Fprintf(os.Stderr, "%s live stream unauthorized (HTTP %d); check `emmlin login` (retrying in %s)\n",
				time.Now().Format(time.RFC3339), resp.StatusCode, maxBackoff)
			if !sleepContext(ctx, maxBackoff) {
				return
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			fmt.Fprintf(os.Stderr, "%s live stream HTTP %d (retrying in %s)\n",
				time.Now().Format(time.RFC3339), resp.StatusCode, backoff)
			if !sleepContext(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}

		// Connected cleanly -> reset backoff
		backoff = 3 * time.Second
		fmt.Printf("%s live stream connected (%s)\n", time.Now().Format(time.RFC3339), deviceName)
		if onConnected != nil {
			onConnected()
		}

		// Watchdog closes half-open TCP sockets left behind after laptop sleep if no
		// SSE heartbeat (`: ping` every 25s) arrives within sseIdleTimeout.
		streamCtx, cancelStream := context.WithCancel(ctx)
		idleTimer := time.AfterFunc(sseIdleTimeout, func() {
			cancelStream()
			_ = resp.Body.Close()
		})
		err = readSyncEventStreamWithActivity(streamCtx, resp.Body, func() {
			idleTimer.Reset(sseIdleTimeout)
		}, func() {
			select {
			case triggerCh <- struct{}{}:
			default:
				// Already a pending remote trigger
			}
		}, func(isin string) {
			select {
			case candleCh <- isin:
			default:
			}
		})
		idleTimer.Stop()
		cancelStream()
		_ = resp.Body.Close()

		if ctx.Err() != nil {
			return
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s live stream closed: %v (reconnecting in %s)\n",
				time.Now().Format(time.RFC3339), err, backoff)
		} else {
			fmt.Fprintf(os.Stderr, "%s live stream ended (reconnecting in %s)\n",
				time.Now().Format(time.RFC3339), backoff)
		}
		if !sleepContext(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff, maxBackoff)
	}
}

// readSyncEventStream parses Server-Sent Events and invokes callbacks exclusively on
// `event: sync_now` and `event: fetch_candles` (with strictly validated 12-char ISIN).
// All other event names, comments (`: ping`), and payload bodies are strictly ignored.
func readSyncEventStream(ctx context.Context, r io.Reader, onSyncNow func(), onFetchCandles ...func(string)) error {
	var candleCb func(string)
	if len(onFetchCandles) > 0 {
		candleCb = onFetchCandles[0]
	}
	return readSyncEventStreamWithActivity(ctx, r, nil, onSyncNow, candleCb)
}

func readSyncEventStreamWithActivity(ctx context.Context, r io.Reader, onActivity func(), onSyncNow func(), onFetchCandles func(string)) error {
	scanner := bufio.NewScanner(r)
	// Bound line size to 64 KiB so a malformed server can never exhaust memory
	scanner.Buffer(make([]byte, 4096), 64*1024)

	var currentEvent string
	var currentData strings.Builder
	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if onActivity != nil {
			onActivity()
		}
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			switch currentEvent {
			case "sync_now":
				if onSyncNow != nil {
					onSyncNow()
				}
			case "fetch_candles":
				if onFetchCandles != nil {
					var payload struct {
						ISIN string `json:"isin"`
					}
					if err := json.Unmarshal([]byte(currentData.String()), &payload); err == nil {
						if validISIN, ok := syncer.IsValidISIN(payload.ISIN); ok {
							onFetchCandles(validISIN)
						}
					}
				}
			}
			currentEvent = ""
			currentData.Reset()
			continue
		}
		if strings.HasPrefix(line, ":") {
			// SSE heartbeat/comment
			continue
		}
		if strings.HasPrefix(line, "event:") {
			currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			if currentData.Len() > 0 {
				currentData.WriteByte('\n')
			}
			currentData.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	return scanner.Err()
}

func nextBackoff(cur, max time.Duration) time.Duration {
	next := cur * 2
	if next > max {
		return max
	}
	return next
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
