package cli

import (
	"strings"
	"testing"
	"time"
)

func TestResolveSyncIntervalClampsAndDefaults(t *testing.T) {
	if d, clamped := resolveSyncInterval(""); d != 2*time.Hour || clamped {
		t.Fatalf("expected default 2h, got %s (clamped=%v)", d, clamped)
	}
	if d, clamped := resolveSyncInterval("5m"); d != 30*time.Minute || !clamped {
		t.Fatalf("expected 5m clamped to 30m, got %s (clamped=%v)", d, clamped)
	}
	if d, clamped := resolveSyncInterval("3h"); d != 3*time.Hour || clamped {
		t.Fatalf("expected 3h unchanged, got %s (clamped=%v)", d, clamped)
	}
}

func TestRenderLaunchdPlist(t *testing.T) {
	xmlStr := renderLaunchdPlist(agentSpec{
		ExecPath: "/usr/local/bin/emmlin",
		HomeDir:  "/Users/trader",
		LogPath:  "/Users/trader/Library/Logs/emmlin-sync.log",
		PathEnv:  "/opt/homebrew/bin:/usr/bin:/bin",
		Interval: 2 * time.Hour,
	})

	checks := []string{
		"<string>com.emmlin.sync</string>",
		"<string>/usr/local/bin/emmlin</string>",
		"<string>sync</string>",
		"<integer>7200</integer>",
		"<key>RunAtLoad</key>",
		"<true/>",
		"<string>/opt/homebrew/bin:/usr/bin:/bin</string>",
		"<string>/Users/trader/Library/Logs/emmlin-sync.log</string>",
	}
	for _, want := range checks {
		if !strings.Contains(xmlStr, want) {
			t.Fatalf("launchd plist missing %q:\n%s", want, xmlStr)
		}
	}
}

func TestRenderSystemdUnits(t *testing.T) {
	spec := agentSpec{
		ExecPath: "/usr/local/bin/emmlin",
		HomeDir:  "/home/trader",
		PathEnv:  "/home/trader/.local/bin:/usr/bin:/bin",
		Interval: 2 * time.Hour,
	}
	svc := renderSystemdService(spec)
	if !strings.Contains(svc, `ExecStart="/usr/local/bin/emmlin" sync`) {
		t.Fatalf("unexpected service unit:\n%s", svc)
	}
	if !strings.Contains(svc, "Type=oneshot") {
		t.Fatalf("expected oneshot service:\n%s", svc)
	}

	timer := renderSystemdTimer(spec)
	if !strings.Contains(timer, "OnUnitActiveSec=7200s") || !strings.Contains(timer, "Persistent=true") {
		t.Fatalf("unexpected timer unit:\n%s", timer)
	}
}

func TestRenderLiveAutostartUnits(t *testing.T) {
	spec := agentSpec{
		ExecPath: "/usr/local/bin/emmlin",
		HomeDir:  "/Users/trader",
		LogPath:  "/Users/trader/Library/Logs/emmlin-sync.log",
		PathEnv:  "/opt/homebrew/bin:/usr/bin:/bin",
		Interval: 2 * time.Hour,
		Live:     true,
	}

	plist := renderLaunchdPlist(spec)
	for _, want := range []string{
		"<string>serve</string>",
		"<string>--live</string>",
		"<key>KeepAlive</key>",
		"<true/>",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("live launchd plist missing %q:\n%s", want, plist)
		}
	}
	if strings.Contains(plist, "StartInterval") {
		t.Fatalf("live launchd plist must not set StartInterval:\n%s", plist)
	}

	svc := renderSystemdService(spec)
	for _, want := range []string{
		"Type=simple",
		`ExecStart="/usr/local/bin/emmlin" serve --live --interval 2h0m0s`,
		"Restart=always",
		"WantedBy=default.target",
	} {
		if !strings.Contains(svc, want) {
			t.Fatalf("live systemd unit missing %q:\n%s", want, svc)
		}
	}
}
