package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
)

// Version is injected at release build time via -ldflags.
var Version = "dev"

const (
	githubLatestReleaseURL   = "https://api.github.com/repos/aiwillfixit/emmlin-cli/releases/latest"
	updateCheckTTL           = 24 * time.Hour
	diagnosticUpdateCheckTTL = 5 * time.Minute
	curlUpdateCommand        = "curl -fsSL https://raw.githubusercontent.com/aiwillfixit/emmlin-cli/main/install.sh | sh"
	powershellUpdateCommand  = "irm https://raw.githubusercontent.com/aiwillfixit/emmlin-cli/main/install.ps1 | iex"
	brewUpdateCommand        = "brew upgrade emmlin"
	recommendedSCVersion     = "1.4.0"
	githubLatestSCReleaseURL = "https://api.github.com/repos/ScalableCapital/scalable-cli/releases/latest"
	brewSCUpdateCommand      = "brew upgrade scalablecapital/tap/scalable-cli"
	scReleasesURL            = "https://github.com/ScalableCapital/scalable-cli/releases"
)

type updateCache struct {
	CheckedAt     time.Time `json:"checked_at"`
	LatestVersion string    `json:"latest_version"`
}

func updateCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "emmlin", "update-check.json")
}

func scUpdateCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "emmlin", "sc-update-check.json")
}

func loadUpdateCache(path string) (updateCache, bool) {
	if path == "" {
		return updateCache{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return updateCache{}, false
	}
	var c updateCache
	if json.Unmarshal(data, &c) != nil || c.LatestVersion == "" {
		return updateCache{}, false
	}
	return c, true
}

func saveUpdateCache(path string, c updateCache) {
	if path == "" {
		return
	}
	data, err := json.Marshal(c)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, data, 0o600)
}

func parseSemver(raw string) ([3]int, bool) {
	clean := strings.TrimSpace(strings.TrimPrefix(raw, "v"))
	if idx := strings.IndexAny(clean, "-+"); idx >= 0 {
		clean = clean[:idx]
	}
	parts := strings.Split(clean, ".")
	if len(parts) != 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

func isNewerVersion(latest, current string) bool {
	l, okL := parseSemver(latest)
	c, okC := parseSemver(current)
	if !okL || !okC {
		return false
	}
	for i := 0; i < 3; i++ {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func updateCommandForExecutable(exePath string) string {
	resolved := exePath
	if real, err := filepath.EvalSymlinks(exePath); err == nil {
		resolved = real
	}
	// Real Homebrew installs symlink /opt/homebrew/bin/emmlin -> .../Cellar/emmlin/<ver>/bin/emmlin.
	// Direct install.sh binaries placed in /opt/homebrew/bin/emmlin do NOT resolve into Cellar.
	if strings.Contains(strings.ToLower(resolved), "/cellar/") {
		return brewUpdateCommand
	}
	return curlUpdateCommand
}

func suggestedUpdateCommand() string {
	if runtime.GOOS == "windows" {
		return powershellUpdateCommand
	}
	exe, err := os.Executable()
	if err != nil {
		return curlUpdateCommand
	}
	return updateCommandForExecutable(exe)
}

func suggestedSCUpdateCommand(scBinPath string) string {
	if runtime.GOOS == "windows" {
		return "Download latest Windows ZIP from " + scReleasesURL
	}
	resolved := scBinPath
	if scBinPath != "" {
		if real, err := filepath.EvalSymlinks(scBinPath); err == nil {
			resolved = real
		}
	}
	lower := strings.ToLower(resolved)
	if strings.Contains(lower, "/cellar/") || strings.Contains(lower, "/homebrew/") {
		return brewSCUpdateCommand
	}
	return scReleasesURL + " (or: " + brewSCUpdateCommand + ")"
}

func loadConfiguredSCPath() string {
	path, err := config.DefaultPath()
	if err != nil {
		return ""
	}
	cfg, err := config.Load(path)
	if err != nil {
		return ""
	}
	return cfg.SCPath
}

func checkSCUpdate(ctx context.Context, currentVersion string, ttl time.Duration) (latest string, outdated bool) {
	if os.Getenv("EMMLIN_NO_UPDATE_CHECK") == "1" {
		return "", false
	}
	if _, ok := parseSemver(currentVersion); !ok {
		return "", false
	}

	cachePath := scUpdateCachePath()
	now := time.Now().UTC()

	if cached, ok := loadUpdateCache(cachePath); ok && isUpdateCacheFresh(cached, now, ttl) {
		latest = cached.LatestVersion
	} else {
		fetchCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		defer cancel()
		tag, err := fetchLatestReleaseVersion(fetchCtx, githubLatestSCReleaseURL)
		if err == nil && tag != "" {
			latest = tag
			saveUpdateCache(cachePath, updateCache{CheckedAt: now, LatestVersion: latest})
		} else if isNewerVersion(recommendedSCVersion, currentVersion) {
			latest = formatVersion(recommendedSCVersion)
		}
	}

	if latest == "" {
		return "", false
	}
	return formatVersion(latest), isNewerVersion(latest, currentVersion)
}

func maybeNotifySCUpdate(scPath string, ttl time.Duration) {
	if os.Getenv("EMMLIN_NO_UPDATE_CHECK") == "1" {
		return
	}
	client := sc.New(scPath)
	binPath, err := client.BinaryPath()
	if err != nil {
		return
	}
	caps, err := client.Capabilities()
	if err != nil || caps.Version == "" {
		return
	}
	latest, outdated := checkSCUpdate(context.Background(), caps.Version, ttl)
	if !outdated {
		return
	}
	fmt.Fprintf(os.Stderr, "\nA newer Scalable CLI (sc) is available: %s (current: %s)\n", latest, formatVersion(caps.Version))
	fmt.Fprintf(os.Stderr, "Update with:\n  %s\n", suggestedSCUpdateCommand(binPath))
}

func fetchLatestReleaseVersion(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "emmlin-cli/"+Version)

	client := &http.Client{Timeout: 2500 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("release check returned %s", resp.Status)
	}
	var payload struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", err
	}
	return strings.TrimSpace(payload.TagName), nil
}

// maybeNotifyUpdate checks at most once per 24h for a newer GitHub release and
// prints a non-intrusive update hint to stderr. Never fails the calling command.
func maybeNotifyUpdate() {
	maybeNotifyUpdateWithTTL(updateCheckTTL)
}

func isUpdateCacheFresh(cached updateCache, now time.Time, ttl time.Duration) bool {
	if cached.LatestVersion == "" || ttl <= 0 {
		return false
	}
	return now.Sub(cached.CheckedAt) < ttl
}

func maybeNotifyUpdateWithTTL(ttl time.Duration) {
	if os.Getenv("EMMLIN_NO_UPDATE_CHECK") == "1" {
		return
	}
	if _, ok := parseSemver(Version); !ok {
		// Skip automatic nag for local `dev` builds
		return
	}

	cachePath := updateCachePath()
	now := time.Now().UTC()
	latest := ""

	if cached, ok := loadUpdateCache(cachePath); ok && isUpdateCacheFresh(cached, now, ttl) {
		latest = cached.LatestVersion
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		defer cancel()
		tag, err := fetchLatestReleaseVersion(ctx, githubLatestReleaseURL)
		if err != nil || tag == "" {
			return
		}
		latest = tag
		saveUpdateCache(cachePath, updateCache{CheckedAt: now, LatestVersion: latest})
	}

	if isNewerVersion(latest, Version) {
		fmt.Fprintf(os.Stderr, "\nA newer version of emmlin is available: %s (current: %s)\n", latest, formatVersion(Version))
		fmt.Fprintf(os.Stderr, "Update with:\n  %s\n", suggestedUpdateCommand())
	}
}

func formatVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || v == "dev" {
		return "dev"
	}
	if strings.HasPrefix(v, "v") {
		return v
	}
	return "v" + v
}

func runVersion() error {
	fmt.Printf("emmlin %s\n", formatVersion(Version))
	return nil
}

func runUpdate() error {
	fmt.Printf("current version: %s\n", formatVersion(Version))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	latest, err := fetchLatestReleaseVersion(ctx, githubLatestReleaseURL)
	if err != nil {
		fmt.Printf("could not check latest release: %v\n", err)
		fmt.Printf("\nTo update manually, run:\n  %s\n", suggestedUpdateCommand())
	} else {
		saveUpdateCache(updateCachePath(), updateCache{CheckedAt: time.Now().UTC(), LatestVersion: latest})
		fmt.Printf("latest release:  %s\n", formatVersion(latest))
		if isNewerVersion(latest, Version) || Version == "dev" {
			fmt.Printf("\nUpdate with:\n  %s\n", suggestedUpdateCommand())
		} else {
			fmt.Println("emmlin is already up to date.")
		}
	}

	scClient := sc.New(loadConfiguredSCPath())
	if scBin, binErr := scClient.BinaryPath(); binErr == nil {
		if caps, capErr := scClient.Capabilities(); capErr == nil && caps.Version != "" {
			fmt.Printf("\nsc version:      %s\n", formatVersion(caps.Version))
			scCtx, scCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer scCancel()
			latestSC, outdated := checkSCUpdate(scCtx, caps.Version, 0)
			if latestSC != "" {
				fmt.Printf("latest sc:       %s\n", latestSC)
			}
			if outdated {
				fmt.Printf("Update Scalable CLI with:\n  %s\n", suggestedSCUpdateCommand(scBin))
			} else if latestSC != "" {
				fmt.Println("Scalable CLI (sc) is already up to date.")
			}
		}
	}
	return nil
}
