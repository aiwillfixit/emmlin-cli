package cli

import (
	"fmt"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
)

func runStatus(_ []string) error {
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Printf("config: missing (%v)\n", err)
	} else {
		fmt.Printf("config: %s\n", path)
		fmt.Printf("server: %s\n", cfg.ServerURL)
		fmt.Printf("sync_interval: %s\n", cfg.SyncInterval)
		if cfg.LastSyncAt != nil {
			fmt.Printf("last_sync: %s\n", cfg.LastSyncAt.Local())
		} else {
			fmt.Println("last_sync: never")
		}
	}

	client := sc.New(cfg.SCPath)
	who, err := client.Identity()
	if err != nil {
		fmt.Printf("sc session: unavailable (%v)\n", err)
		fmt.Println("hint: run sc login --local-read-only")
		return nil
	}
	fmt.Printf("sc session: ok (%s)\n", who.Label)
	switch {
	case who.LocalReadOnly != nil && *who.LocalReadOnly:
		fmt.Println("sc mode: local read-only")
	case who.LocalReadOnly != nil:
		fmt.Println("sc mode: orders allowed on this session")
	}
	return nil
}
