package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
)

func runInit(_ []string) error {
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("config already exists at %s", config.DisplayPath(path))
	}

	cfg := config.Default()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := cfg.Save(path); err != nil {
		return err
	}
	fmt.Printf("Wrote %s\n", config.DisplayPath(path))
	fmt.Println("Next: set server_url + api_token, then run: sc login --local-read-only && emmlin sync")
	return nil
}
