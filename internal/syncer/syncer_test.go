package syncer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
)

func TestVerifyServerTokenAndPreFlightAbort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/session" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer valid-tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"authenticated":true,"app_version":"v0.3.2","user":{"display_name":"Alpha"}}`))
	}))
	defer srv.Close()

	// Valid token returns session metadata
	sess, err := VerifyServerToken(config.Config{
		ServerURL: srv.URL,
		APIToken:  "valid-tok",
	})
	if err != nil {
		t.Fatalf("expected valid session, got err=%v", err)
	}
	if !sess.Authenticated || sess.DisplayName != "Alpha" || sess.AppVersion != "v0.3.2" {
		t.Fatalf("unexpected session: %+v", sess)
	}

	// Revoked / invalid token returns ErrServerTokenInvalid
	_, err = VerifyServerToken(config.Config{
		ServerURL: srv.URL,
		APIToken:  "revoked-tok",
	})
	if !errors.Is(err, ErrServerTokenInvalid) {
		t.Fatalf("expected ErrServerTokenInvalid, got: %v", err)
	}

	// RunWithProgress aborts on invalid token BEFORE invoking sc binary
	_, err = RunWithProgress(
		config.Config{
			ServerURL: srv.URL,
			APIToken:  "revoked-tok",
			SCPath:    "/nonexistent/should/not/be/called",
		},
		sc.New("/nonexistent/should/not/be/called"),
		nil,
	)
	if !errors.Is(err, ErrServerTokenInvalid) {
		t.Fatalf("expected pre-flight ErrServerTokenInvalid before sc check, got: %v", err)
	}
}

func TestDescribeAndReportNotLoggedIn(t *testing.T) {
	err := fmt.Errorf("%w: sc whoami: No active session. Run 'sc login'. (run `sc login --local-read-only`)", sc.ErrNotLoggedIn)
	code, message := DescribeSyncError(err)
	if code != "sc_not_logged_in" {
		t.Fatalf("code=%q", code)
	}
	if !strings.Contains(message, "No active session") || !strings.Contains(message, "sc login --local-read-only") {
		t.Fatalf("message=%q", message)
	}

	var gotAuth string
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sync/result" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		if jerr := json.Unmarshal(body, &got); jerr != nil {
			t.Errorf("decode: %v", jerr)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"sc_session":"not_logged_in"}`))
	}))
	defer srv.Close()

	if repErr := ReportSyncResult(config.Config{ServerURL: srv.URL, APIToken: "tok"}, false, code, message); repErr != nil {
		t.Fatalf("report: %v", repErr)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("auth=%q", gotAuth)
	}
	if got["ok"] != false || got["code"] != "sc_not_logged_in" {
		t.Fatalf("body=%v", got)
	}
	if !strings.Contains(fmt.Sprint(got["message"]), "No active session") {
		t.Fatalf("body=%v", got)
	}
}

func TestDescribeRefreshRetryableIsNotLoggedOut(t *testing.T) {
	err := fmt.Errorf("%w: sc whoami: transient DNS failure", sc.ErrRefreshRetryable)
	code, message := DescribeSyncError(err)
	if code != "sc_session_unavailable" {
		t.Fatalf("expected sc_session_unavailable, got %q", code)
	}
	if !strings.Contains(message, "transient DNS failure") {
		t.Fatalf("unexpected message=%q", message)
	}
}

func TestDescribeBackendGraphQL(t *testing.T) {
	err := fmt.Errorf("%w: sc broker overview: INTERNAL_SERVER_ERROR", sc.ErrBackendGraphQL)
	code, message := DescribeSyncError(err)
	if code != "sc_backend_error" {
		t.Fatalf("expected sc_backend_error, got %q", code)
	}
	if !strings.Contains(message, "INTERNAL_SERVER_ERROR") {
		t.Fatalf("unexpected message=%q", message)
	}
}
