package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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

// ExtraPortfolio configures an additional read-only broker portfolio (e.g. a Scalable Junior depot)
// queried via `sc ... --portfolio-id <ID>`. The raw ID stays local and is SHA-256 hashed before upload.
type ExtraPortfolio struct {
	ID    string `yaml:"id"`
	Label string `yaml:"label"`
	Kind  string `yaml:"kind,omitempty"` // "junior" (default) or "broker"
}

type Config struct {
	ServerURL       string           `yaml:"server_url"`
	APIToken        string           `yaml:"api_token"`
	SCPath          string           `yaml:"sc_path"`
	SyncInterval    string           `yaml:"sync_interval"`
	LastSyncAt      *time.Time       `yaml:"last_sync_at,omitempty"`
	ExtraPortfolios []ExtraPortfolio `yaml:"extra_portfolios,omitempty"`
}

var portfolioIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{6,64}$`)

// ValidatePortfolioID verifies a Scalable portfolio ID format (alphanumeric, _ or -, 6..64 chars).
func ValidatePortfolioID(raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	if !portfolioIDPattern.MatchString(clean) {
		return "", fmt.Errorf("invalid portfolio ID %q (expected 6-64 characters: A-Z, a-z, 0-9, _ or -)", raw)
	}
	return clean, nil
}

// MaskPortfolioID masks a Scalable portfolio ID for safe terminal output.
func MaskPortfolioID(id string) string {
	clean := strings.TrimSpace(id)
	if len(clean) <= 8 {
		return "****"
	}
	return clean[:4] + "…" + clean[len(clean)-3:]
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
