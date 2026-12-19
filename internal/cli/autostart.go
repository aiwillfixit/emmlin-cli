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
	windowsTaskName        = "EmmlinSync"
	autostartDefaultPeriod = 2 * time.Hour
	autostartMinPeriod     = 30 * time.Minute
)

type agentSpec struct {
	ExecPath string
	HomeDir  string
	LogPath  string
	PathEnv  string
	Interval time.Duration
	Live     bool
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
emmlin autostart — manage background sync (launchd on macOS, systemd on Linux)

Usage:
  emmlin autostart install [--interval 2h]          Install scheduled one-shot sync (default, no persistent connection)
  emmlin autostart install --live [--interval 2h]   Opt-in live daemon (keeps outbound SSE stream for remote "Sync now")
  emmlin autostart status                           Show background sync mode, status & log path
  emmlin autostart uninstall                        Stop & remove background sync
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
	if spec.Live {
		return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>serve</string>
		<string>--live</string>
		<string>--interval</string>
		<string>%s</string>
	</array>
	<key>KeepAlive</key>
	<true/>
	<key>RunAtLoad</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>10</integer>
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
			xmlEscape(spec.Interval.String()),
			xmlEscape(spec.HomeDir),
			xmlEscape(spec.PathEnv),
			xmlEscape(spec.LogPath),
			xmlEscape(spec.LogPath),
		)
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
	if spec.Live {
		return fmt.Sprintf(`[Unit]
Description=Emmlin Read-Only Portfolio Sync (Live Opt-In Daemon)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%q serve --live --interval %s
Restart=always
RestartSec=10
Environment="HOME=%s"
Environment="PATH=%s"

[Install]
WantedBy=default.target
`, spec.ExecPath, spec.Interval.String(), spec.HomeDir, spec.PathEnv)
	}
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
	liveFlag := fs.Bool("live", false, "Opt-in: run persistent daemon with outbound SSE stream for remote 'Sync now'")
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
		Live:     *liveFlag,
	}

	switch runtime.GOOS {
	case "darwin":
		return installLaunchd(spec)
	case "linux":
		return installSystemd(spec)
	case "windows":
		return installWindowsTask(spec)
	default:
		return fmt.Errorf("autostart is currently supported on macOS, Linux, and Windows (got %s); use `emmlin serve` instead", runtime.GOOS)
	}
}

func installWindowsTask(spec agentSpec) error {
	var args []string
	var modeLabel string
	if spec.Live {
		tr := fmt.Sprintf(`"%s" serve --live`, spec.ExecPath)
		args = []string{"/Create", "/TN", windowsTaskName, "/SC", "ONLOGON", "/TR", tr, "/F"}
		modeLabel = "live (opt-in daemon with outbound SSE stream for remote 'Sync now')"
	} else {
		mins := int(spec.Interval.Minutes())
		if mins < 30 {
			mins = 30
		}
		tr := fmt.Sprintf(`"%s" sync`, spec.ExecPath)
		args = []string{"/Create", "/TN", windowsTaskName, "/SC", "MINUTE", "/MO", strconv.Itoa(mins), "/TR", tr, "/F"}
		modeLabel = "scheduled (one-shot timer, no persistent connection)"
	}

	if out, err := exec.Command("schtasks", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks /Create failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	if spec.Live {
		// Best-effort immediate start so the user doesn't have to log out and back in
		_ = exec.Command("schtasks", "/Run", "/TN", windowsTaskName).Run()
	}

	fmt.Printf("autostart installed (Windows Task Scheduler)\n")
	fmt.Printf("  task:     %s\n", windowsTaskName)
	fmt.Printf("  mode:     %s\n", modeLabel)
	fmt.Printf("  interval: every %s\n", spec.Interval)
	return nil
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

	modeLabel := "scheduled (one-shot timer, no persistent connection)"
	if spec.Live {
		modeLabel = "live (opt-in daemon with outbound SSE stream for remote 'Sync now')"
	}
	fmt.Printf("autostart installed (macOS launchd)\n")
	fmt.Printf("  mode:     %s\n", modeLabel)
	fmt.Printf("  plist:    %s\n", config.DisplayPath(plistPath))
	fmt.Printf("  interval: every %s\n", spec.Interval)
	fmt.Printf("  log:      %s\n", config.DisplayPath(spec.LogPath))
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

	if spec.Live {
		// Switching to live daemon: disable and remove any previous timer unit
		_ = exec.Command("systemctl", "--user", "disable", "--now", systemdUnitBase+".timer").Run()
		_ = os.Remove(timerPath)
		if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl daemon-reload failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		if out, err := exec.Command("systemctl", "--user", "enable", "--now", systemdUnitBase+".service").CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl enable service failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		fmt.Printf("autostart installed (Linux systemd --user)\n")
		fmt.Printf("  mode:     live (opt-in daemon with outbound SSE stream for remote 'Sync now')\n")
		fmt.Printf("  service:  %s\n", config.DisplayPath(servicePath))
		fmt.Printf("  interval: every %s\n", spec.Interval)
		fmt.Printf("  logs:     journalctl --user -u %s.service\n", systemdUnitBase)
		return nil
	}

	// Scheduled one-shot mode: disable any previous persistent service enablement
	_ = exec.Command("systemctl", "--user", "disable", "--now", systemdUnitBase+".service").Run()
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
	fmt.Printf("  mode:     scheduled (one-shot timer, no persistent connection)\n")
	fmt.Printf("  timer:    %s\n", config.DisplayPath(timerPath))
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
		fmt.Printf("autostart uninstalled (removed %s)\n", config.DisplayPath(plistPath))
		return nil
	case "linux":
		servicePath, timerPath := systemdUnitPaths(homeDir)
		_ = exec.Command("systemctl", "--user", "disable", "--now", systemdUnitBase+".timer").Run()
		_ = exec.Command("systemctl", "--user", "disable", "--now", systemdUnitBase+".service").Run()
		_ = os.Remove(timerPath)
		_ = os.Remove(servicePath)
		_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
		fmt.Printf("autostart uninstalled (removed %s and %s)\n", config.DisplayPath(servicePath), config.DisplayPath(timerPath))
		return nil
	case "windows":
		_ = exec.Command("schtasks", "/End", "/TN", windowsTaskName).Run()
		_ = exec.Command("schtasks", "/Delete", "/TN", windowsTaskName, "/F").Run()
		fmt.Printf("autostart uninstalled (removed Windows Task Scheduler task %s)\n", windowsTaskName)
		return nil
	default:
		return fmt.Errorf("autostart is currently supported on macOS, Linux, and Windows (got %s)", runtime.GOOS)
	}
}

func detectInstalledMode(unitContent string) string {
	if strings.Contains(unitContent, "--live") {
		return "live (outbound SSE stream for remote 'Sync now')"
	}
	return "scheduled (one-shot timer, no persistent connection)"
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
		raw, readErr := os.ReadFile(plistPath)
		installed := readErr == nil
		domain := "gui/" + strconv.Itoa(os.Getuid()) + "/" + launchdLabel
		loaded := exec.Command("launchctl", "print", domain).Run() == nil

		fmt.Printf("autostart:  macOS launchd (%s)\n", launchdLabel)
		fmt.Printf("installed:  %v\n", installed)
		if installed {
			fmt.Printf("mode:       %s\n", detectInstalledMode(string(raw)))
		}
		fmt.Printf("loaded:     %v\n", loaded)
		fmt.Printf("plist:      %s\n", config.DisplayPath(plistPath))
		fmt.Printf("log:        %s\n", config.DisplayPath(launchdLogPath(homeDir)))
	case "linux":
		servicePath, timerPath := systemdUnitPaths(homeDir)
		rawSvc, svcErr := os.ReadFile(servicePath)
		_, timerErr := os.Stat(timerPath)
		isLive := svcErr == nil && strings.Contains(string(rawSvc), "--live")
		installed := svcErr == nil && (isLive || timerErr == nil)
		unitToCheck := systemdUnitBase + ".timer"
		if isLive {
			unitToCheck = systemdUnitBase + ".service"
		}
		active := exec.Command("systemctl", "--user", "is-active", "--quiet", unitToCheck).Run() == nil

		fmt.Printf("autostart:  Linux systemd --user (%s)\n", unitToCheck)
		fmt.Printf("installed:  %v\n", installed)
		if installed {
			fmt.Printf("mode:       %s\n", detectInstalledMode(string(rawSvc)))
		}
		fmt.Printf("active:     %v\n", active)
		if isLive {
			fmt.Printf("service:    %s\n", config.DisplayPath(servicePath))
		} else {
			fmt.Printf("timer:      %s\n", config.DisplayPath(timerPath))
		}
	case "windows":
		installed := exec.Command("schtasks", "/Query", "/TN", windowsTaskName, "/FO", "LIST").Run() == nil
		fmt.Printf("autostart:  Windows Task Scheduler (%s)\n", windowsTaskName)
		fmt.Printf("installed:  %v\n", installed)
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
