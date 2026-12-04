package cli

import (
	"fmt"
	"os"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
	"github.com/aiwillfixit/emmlin-cli/internal/syncer"
)

func runCandles(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: emmlin candles <ISIN> (e.g. emmlin candles US31188V1008)")
	}
	isin, ok := syncer.IsValidISIN(args[0])
	if !ok {
		return fmt.Errorf("invalid ISIN %q (expected 12-character ISIN like US31188V1008)", args[0])
	}

	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	client := sc.New(cfg.SCPath)
	fmt.Fprintf(os.Stderr, "Fetching read-only candlesticks for %s…\n", isin)
	stored, err := syncer.FetchCandlesForISIN(cfg, client, isin)
	if err != nil {
		return err
	}
	fmt.Printf("uploaded %d candlestick series for %s\n", stored, isin)
	return nil
}
