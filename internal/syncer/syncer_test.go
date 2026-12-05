package syncer

import (
	"errors"
	"net/http"
	"net/http/httptest"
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
