package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
)

func TestLoginDeviceFlowSavesToken(t *testing.T) {
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/device/start":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(deviceStartResp{
				DeviceCode:      "dev-secret-code-1234567890",
				UserCode:        "ABCD-1234",
				VerificationURL: "http://example.test/connect?code=ABCD-1234",
				ExpiresIn:       30,
				Interval:        1,
			})
		case "/v1/auth/device/poll":
			w.Header().Set("Content-Type", "application/json")
			if polls.Add(1) == 1 {
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(map[string]string{"status": "pending"})
				return
			}
			_ = json.NewEncoder(w).Encode(devicePollResp{
				Status:    "approved",
				APIToken:  "scy_live_testtoken123456",
				ServerURL: "http://example.test",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	err := loginDeviceFlow(ctx, srv.Client(), srv.URL, "Test-Mac", cfgPath, config.Default(), false)
	if err != nil {
		t.Fatalf("loginDeviceFlow failed: %v", err)
	}

	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load config failed: %v", err)
	}
	if loaded.APIToken != "scy_live_testtoken123456" {
		t.Fatalf("expected token scy_live_testtoken123456, got %q", loaded.APIToken)
	}
	if loaded.ServerURL != srv.URL {
		t.Fatalf("expected server %q, got %q", srv.URL, loaded.ServerURL)
	}
}
