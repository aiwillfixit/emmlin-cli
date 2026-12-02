package cli

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
	"github.com/aiwillfixit/emmlin-cli/internal/syncer"
)

func runServe(_ []string) error {
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}

	const (
		defaultSyncInterval = 2 * time.Hour
		minSyncInterval     = 30 * time.Minute
	)
	interval, err := time.ParseDuration(cfg.SyncInterval)
	if err != nil || interval <= 0 {
		interval = defaultSyncInterval
	} else if interval < minSyncInterval {
		fmt.Fprintf(os.Stderr, "sync_interval %s is too aggressive for Scalable rate limits; clamping to %s\n", interval, minSyncInterval)
		interval = minSyncInterval
	}

	client := sc.New(cfg.SCPath)
	fmt.Printf("emmlin serve: sync every %s → %s\n", interval, cfg.ServerURL)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	doSync := func() {
		result, err := syncer.Run(cfg, client)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sync failed: %v\n", err)
			return
		}
		now := time.Now().UTC()
		cfg.LastSyncAt = &now
		_ = cfg.Save(path)
		fmt.Printf("%s synced holdings=%d tx=%d uploaded=%v\n",
			now.Format(time.RFC3339), result.Holdings, result.Transactions, result.Uploaded)
	}

	doSync()

	for {
		select {
		case <-ticker.C:
			doSync()
		case <-stop:
			fmt.Println("shutting down")
			return nil
		}
	}
}
