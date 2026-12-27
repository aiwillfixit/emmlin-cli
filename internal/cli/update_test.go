package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		latest  string
		current string
		want    bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"0.1.1", "0.1.0", true},
		{"v1.0.0", "0.9.9", true},
		{"v0.1.0", "0.1.0", false},
		{"1.4.0", "1.3.0", true},
		{"1.4.0", "1.4.0", false},
		{"1.5.1", "1.4.0", true},
		{"1.5.1", "1.5.1", false},
		{"v0.1.0", "v0.2.0", false},
		{"v0.1.0", "dev", false},
		{"invalid", "0.1.0", false},
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.latest, tc.current); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}

func TestFetchLatestReleaseVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v0.2.1"}`))
	}))
	defer srv.Close()

	got, err := fetchLatestReleaseVersion(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "v0.2.1" {
		t.Fatalf("expected v0.2.1, got %q", got)
	}
}

func TestUpdateCommandForExecutable(t *testing.T) {
	if got := updateCommandForExecutable("/opt/homebrew/bin/emmlin"); got != curlUpdateCommand {
		t.Fatalf("expected curl command for direct /opt/homebrew/bin install, got %q", got)
	}
	if got := updateCommandForExecutable("/opt/homebrew/Cellar/emmlin/0.1.1/bin/emmlin"); got != brewUpdateCommand {
		t.Fatalf("expected brew command for Cellar install, got %q", got)
	}
}

func TestIsUpdateCacheFresh(t *testing.T) {
	now := time.Now().UTC()
	tenMinsAgo := updateCache{CheckedAt: now.Add(-10 * time.Minute), LatestVersion: "v0.2.0"}
	if isUpdateCacheFresh(tenMinsAgo, now, diagnosticUpdateCheckTTL) {
		t.Fatalf("expected 10m-old cache to be stale for diagnostic 5m TTL")
	}
	if !isUpdateCacheFresh(tenMinsAgo, now, updateCheckTTL) {
		t.Fatalf("expected 10m-old cache to remain fresh for 24h TTL")
	}
}

func TestSuggestedSCUpdateCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		got := suggestedSCUpdateCommand(`C:\tools\scalable-cli.exe`)
		if !strings.Contains(got, scReleasesURL) {
			t.Fatalf("expected releases URL on windows, got %q", got)
		}
		return
	}
	if brewSCUpdateCommand != "brew upgrade scalablecapital/tap/scalable-cli" {
		t.Fatalf("expected scalable-cli formula in brewSCUpdateCommand, got %q", brewSCUpdateCommand)
	}
	if got := suggestedSCUpdateCommand("/opt/homebrew/Cellar/scalable-cli/1.3.0/bin/sc"); got != brewSCUpdateCommand {
		t.Fatalf("expected brew upgrade command for Cellar sc path, got %q", got)
	}
	if got := suggestedSCUpdateCommand("/opt/homebrew/bin/sc"); got != brewSCUpdateCommand {
		t.Fatalf("expected brew upgrade command for /homebrew/ sc path, got %q", got)
	}
	gotGeneric := suggestedSCUpdateCommand("/usr/local/bin/sc")
	if !strings.Contains(gotGeneric, scReleasesURL) || !strings.Contains(gotGeneric, brewSCUpdateCommand) {
		t.Fatalf("expected releases URL with brew note for generic path, got %q", gotGeneric)
	}
}
