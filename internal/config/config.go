package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// DefaultSCBinary returns the default Scalable CLI executable name for the current OS.
// On Windows the official binary is `scalable-cli.exe` to avoid colliding with Windows `sc.exe`.
func DefaultSCBinary() string {
	if runtime.GOOS == "windows" {
		return "scalable-cli.exe"
	}
	return "sc"
}

type Config struct {
	ServerURL    string     `yaml:"server_url"`
	APIToken     string     `yaml:"api_token"`
	SCPath       string     `yaml:"sc_path"`
	SyncInterval string     `yaml:"sync_interval"`
	LastSyncAt   *time.Time `yaml:"last_sync_at,omitempty"`
}

func Default() Config {
	return Config{
		ServerURL:    "https://app.emmlin.com",
		APIToken:     "",
		SCPath:       DefaultSCBinary(),
		SyncInterval: "2h",
	}
}

func DefaultPath() (string, error) {
	if override := os.Getenv("EMMLIN_CONFIG"); override != "" {
		if override == "~" || (len(override) > 1 && override[:2] == "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			if override == "~" {
				return home, nil
			}
			return filepath.Join(home, override[2:]), nil
		}
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "emmlin", "config.yaml"), nil
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	if cfg.SCPath == "" || (runtime.GOOS == "windows" && strings.EqualFold(strings.TrimSpace(cfg.SCPath), "sc")) {
		cfg.SCPath = DefaultSCBinary()
	}
	if cfg.SyncInterval == "" {
		cfg.SyncInterval = "2h"
	}
	if cfg.ServerURL == "" {
		return Config{}, fmt.Errorf("server_url is required")
	}
	return cfg, nil
}

func (c Config) Save(path string) error {
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// DisplayPath shortens paths inside the user's home directory to start with "~"
// so terminal output and screenshots never expose the OS username.
func DisplayPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	return displayPathWithHome(p, home)
}

func displayPathWithHome(p, home string) string {
	cleanPath := filepath.Clean(p)
	cleanHome := filepath.Clean(home)
	if cleanPath == cleanHome {
		return "~"
	}
	sep := string(os.PathSeparator)
	prefix := cleanHome
	if !strings.HasSuffix(prefix, sep) {
		prefix += sep
	}
	if strings.HasPrefix(cleanPath, prefix) {
		return "~" + sep + strings.TrimPrefix(cleanPath, prefix)
	}
	return p
}
