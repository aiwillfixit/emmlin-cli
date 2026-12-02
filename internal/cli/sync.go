package cli

import (
	"fmt"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
	"github.com/aiwillfixit/emmlin-cli/internal/syncer"
)

func runSync(_ []string) error {
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}

	result, err := syncer.Run(cfg, sc.New(cfg.SCPath))
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	cfg.LastSyncAt = &now
	if err := cfg.Save(path); err != nil {
		return err
	}

	fmt.Printf("%s synced holdings=%d transactions=%d uploaded=%v\n",
		now.Local().Format(time.RFC3339), result.Holdings, result.Transactions, result.Uploaded)
	return nil
}
