package cli

import (
	"bytes"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
)

const (
	launchdLabel           = "com.emmlin.sync"
	legacyLaunchdLabel     = "io.scalytics.sync"
	systemdUnitBase        = "emmlin-sync"
	autostartDefaultPeriod = 2 * time.Hour
	autostartMinPeriod     = 30 * time.Minute
)

type agentSpec struct {
	ExecPath string
	HomeDir  string
	LogPath  string
	PathEnv  string
	Interval time.Duration
}

func runAutostart(args []string) error {
	sub := "status"
	rest := []string{}
	if len(args) > 0 {
		sub = args[0]
		rest = args[1:]
	}

	switch sub {
	case "install", "enable":
		return runAutostartInstall(rest)
	case "uninstall", "disable", "remove":
		return runAutostartUninstall()
	case "status":
		return runAutostartStatus()
	case "help", "-h", "--help":
		printAutostartHelp()
		return nil
	default:
		printAutostartHelp()
		return fmt.Errorf("unknown autostart action %q (use: install, uninstall, status)", sub)
	}
}

func printAutostartHelp() {
	fmt.Println(strings.TrimSpace(`
emmlin autostart — manage background periodic sync (launchd on macOS, systemd on Linux)

Usage:
  emmlin autostart install [--interval 2h]   Install & start periodic background sync
  emmlin autostart status                    Show background sync status & log path
  emmlin autostart uninstall                 Stop & remove background sync
`))
}

func resolveSyncInterval(raw string) (time.Duration, bool) {
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || d <= 0 {
		return autostartDefaultPeriod, false
	}
	if d < autostartMinPeriod {
		return autostartMinPeriod, true
	}
	return d, false
}

func buildAgentPath(scPath, homeDir string) string {
	var dirs []string
	seen := map[string]bool{}
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || dir == "." || seen[dir] {
			return
		}
		seen[dir] = true
		dirs = append(dirs, dir)
	}

	if scPath != "" {
		if resolved, err := exec.LookPath(scPath); err == nil {
			add(filepath.Dir(resolved))
		} else if filepath.IsAbs(scPath) {
			add(filepath.Dir(scPath))
		}
	}
	if envPath := os.Getenv("PATH"); envPath != "" {
		for _, p := range filepath.SplitList(envPath) {
			add(p)
		}
	}
	add("/opt/homebrew/bin")
	add("/usr/local/bin")
	if homeDir != "" {
		add(filepath.Join(homeDir, ".local", "bin"))
	}
	add("/usr/bin")
	add("/bin")
	return strings.Join(dirs, string(os.PathListSeparator))
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func renderLaunchdPlist(spec agentSpec) string {
	secs := int(spec.Interval.Seconds())
	if secs < int(autostartMinPeriod.Seconds()) {
		secs = int(autostartMinPeriod.Seconds())
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>sync</string>
	</array>
	<key>StartInterval</key>
	<integer>%d</integer>
	<key>RunAtLoad</key>
	<true/>
	<key>EnvironmentVariables</key>
	<dict>
		<key>HOME</key>
		<string>%s</string>
		<key>PATH</key>
		<string>%s</string>
	</dict>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`,
		xmlEscape(launchdLabel),
		xmlEscape(spec.ExecPath),
		secs,
		xmlEscape(spec.HomeDir),
		xmlEscape(spec.PathEnv),
		xmlEscape(spec.LogPath),
		xmlEscape(spec.LogPath),
	)
}

func renderSystemdService(spec agentSpec) string {
	return fmt.Sprintf(`[Unit]
Description=Emmlin Read-Only Portfolio Sync
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=%q sync
Environment="HOME=%s"
Environment="PATH=%s"
`, spec.ExecPath, spec.HomeDir, spec.PathEnv)
}

func renderSystemdTimer(spec agentSpec) string {
	secs := int(spec.Interval.Seconds())
	if secs < int(autostartMinPeriod.Seconds()) {
		secs = int(autostartMinPeriod.Seconds())
	}
	return fmt.Sprintf(`[Unit]
Description=Run Emmlin Read-Only Portfolio Sync periodically

[Timer]
OnBootSec=2min
OnUnitActiveSec=%ds
RandomizedDelaySec=120
Persistent=true

[Install]
WantedBy=timers.target
`, secs)
}

func launchdPlistPath(homeDir string) string {
	return filepath.Join(homeDir, "Library", "LaunchAgents", launchdLabel+".plist")
}

func launchdLogPath(homeDir string) string {
	return filepath.Join(homeDir, "Library", "Logs", "emmlin-sync.log")
}

func systemdUnitPaths(homeDir string) (servicePath, timerPath string) {
	dir := filepath.Join(homeDir, ".config", "systemd", "user")
	return filepath.Join(dir, systemdUnitBase+".service"), filepath.Join(dir, systemdUnitBase+".timer")
}

func resolveExecutablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		return real, nil
	}
	return exe, nil
}

func runAutostartInstall(args []string) error {
	fs := flag.NewFlagSet("autostart install", flag.ContinueOnError)
	intervalFlag := fs.String("interval", "", "Sync interval (e.g. 2h, 4h; min 30m)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfgPath, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("config not found (%v) — run `emmlin login` first", err)
	}

	rawInterval := cfg.SyncInterval
	if strings.TrimSpace(*intervalFlag) != "" {
		rawInterval = *intervalFlag
	}
	interval, clamped := resolveSyncInterval(rawInterval)
	if clamped {
		fmt.Fprintf(os.Stderr, "interval %q is too aggressive for Scalable rate limits; clamping to %s\n", rawInterval, interval)
	}
	if strings.TrimSpace(*intervalFlag) != "" && cfg.SyncInterval != interval.String() {
		cfg.SyncInterval = interval.String()
		_ = cfg.Save(cfgPath)
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	execPath, err := resolveExecutablePath()
	if err != nil {
		return err
	}

	spec := agentSpec{
		ExecPath: execPath,
		HomeDir:  homeDir,
		LogPath:  launchdLogPath(homeDir),
		PathEnv:  buildAgentPath(cfg.SCPath, homeDir),
		Interval: interval,
	}

	switch runtime.GOOS {
	case "darwin":
		return installLaunchd(spec)
	case "linux":
		return installSystemd(spec)
	default:
		return fmt.Errorf("autostart is currently supported on macOS and Linux (got %s); use `emmlin serve` instead", runtime.GOOS)
	}
}

func installLaunchd(spec agentSpec) error {
	plistPath := launchdPlistPath(spec.HomeDir)
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(spec.LogPath), 0o755); err != nil {
		return err
	}
	content := renderLaunchdPlist(spec)
	if err := os.WriteFile(plistPath, []byte(content), 0o644); err != nil {
		return err
	}

	domain := "gui/" + strconv.Itoa(os.Getuid())
	// Clean up legacy Scalytics LaunchAgent if present so we never run duplicate syncs
	legacyPlist := filepath.Join(spec.HomeDir, "Library", "LaunchAgents", legacyLaunchdLabel+".plist")
	if _, err := os.Stat(legacyPlist); err == nil {
		_ = exec.Command("launchctl", "bootout", domain, legacyPlist).Run()
		_ = exec.Command("launchctl", "unload", legacyPlist).Run()
		_ = os.Remove(legacyPlist)
	}
	// Unload previous version if already loaded (ignore errors if not loaded yet)
	_ = exec.Command("launchctl", "bootout", domain, plistPath).Run()
	_ = exec.Command("launchctl", "unload", plistPath).Run()

	cmd := exec.Command("launchctl", "bootstrap", domain, plistPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		// Fallback for older macOS environments
		legacy := exec.Command("launchctl", "load", "-w", plistPath)
		if lOut, lErr := legacy.CombinedOutput(); lErr != nil {
			return fmt.Errorf("launchctl bootstrap failed: %v (%s); fallback load failed: %v (%s)",
				err, strings.TrimSpace(string(out)), lErr, strings.TrimSpace(string(lOut)))
		}
	}

	fmt.Printf("autostart installed (macOS launchd)\n")
	fmt.Printf("  plist:    %s\n", plistPath)
	fmt.Printf("  interval: every %s (catches up automatically after sleep)\n", spec.Interval)
	fmt.Printf("  log:      %s\n", spec.LogPath)
	return nil
}

func installSystemd(spec agentSpec) error {
	servicePath, timerPath := systemdUnitPaths(spec.HomeDir)
	if err := os.MkdirAll(filepath.Dir(servicePath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(servicePath, []byte(renderSystemdService(spec)), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(timerPath, []byte(renderSystemdTimer(spec)), 0o644); err != nil {
		return err
	}
	if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl daemon-reload failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("systemctl", "--user", "enable", "--now", systemdUnitBase+".timer").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl enable timer failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}

	fmt.Printf("autostart installed (Linux systemd --user)\n")
	fmt.Printf("  timer:    %s\n", timerPath)
	fmt.Printf("  interval: every %s (Persistent=true catches up after sleep)\n", spec.Interval)
	fmt.Printf("  logs:     journalctl --user -u %s.service\n", systemdUnitBase)
	return nil
}

func runAutostartUninstall() error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	switch runtime.GOOS {
	case "darwin":
		plistPath := launchdPlistPath(homeDir)
		domain := "gui/" + strconv.Itoa(os.Getuid())
		_ = exec.Command("launchctl", "bootout", domain, plistPath).Run()
		_ = exec.Command("launchctl", "unload", plistPath).Run()
		if err := os.Remove(plistPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		fmt.Printf("autostart uninstalled (removed %s)\n", plistPath)
		return nil
	case "linux":
		servicePath, timerPath := systemdUnitPaths(homeDir)
		_ = exec.Command("systemctl", "--user", "disable", "--now", systemdUnitBase+".timer").Run()
		_ = os.Remove(timerPath)
		_ = os.Remove(servicePath)
		_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
		fmt.Printf("autostart uninstalled (removed %s and %s)\n", servicePath, timerPath)
		return nil
	default:
		return fmt.Errorf("autostart is currently supported on macOS and Linux (got %s)", runtime.GOOS)
	}
}

func runAutostartStatus() error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	cfgPath, _ := config.DefaultPath()
	cfg, cfgErr := config.Load(cfgPath)

	switch runtime.GOOS {
	case "darwin":
		plistPath := launchdPlistPath(homeDir)
		_, statErr := os.Stat(plistPath)
		installed := statErr == nil
		domain := "gui/" + strconv.Itoa(os.Getuid()) + "/" + launchdLabel
		loaded := exec.Command("launchctl", "print", domain).Run() == nil

		fmt.Printf("autostart:  macOS launchd (%s)\n", launchdLabel)
		fmt.Printf("installed:  %v\n", installed)
		fmt.Printf("loaded:     %v\n", loaded)
		fmt.Printf("plist:      %s\n", plistPath)
		fmt.Printf("log:        %s\n", launchdLogPath(homeDir))
	case "linux":
		_, timerPath := systemdUnitPaths(homeDir)
		_, statErr := os.Stat(timerPath)
		installed := statErr == nil
		active := exec.Command("systemctl", "--user", "is-active", "--quiet", systemdUnitBase+".timer").Run() == nil

		fmt.Printf("autostart:  Linux systemd --user (%s.timer)\n", systemdUnitBase)
		fmt.Printf("installed:  %v\n", installed)
		fmt.Printf("active:     %v\n", active)
		fmt.Printf("timer:      %s\n", timerPath)
	default:
		fmt.Printf("autostart:  unsupported OS (%s)\n", runtime.GOOS)
	}

	if cfgErr == nil {
		interval, _ := resolveSyncInterval(cfg.SyncInterval)
		fmt.Printf("interval:   %s\n", interval)
		if cfg.LastSyncAt != nil {
			fmt.Printf("last sync:  %s\n", cfg.LastSyncAt.Local().Format(time.RFC1123))
		} else {
			fmt.Printf("last sync:  never\n")
		}
	}
	return nil
}
