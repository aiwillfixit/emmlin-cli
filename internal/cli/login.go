package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/httpclient"
)

type deviceStartResp struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_url"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

type devicePollResp struct {
	Status    string `json:"status"`
	APIToken  string `json:"api_token"`
	ServerURL string `json:"server_url"`
}

func runLogin(args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	serverFlag := fs.String("server", "", "Emmlin server URL (e.g. https://app.emmlin.com)")
	nameFlag := fs.String("name", "", "Device label shown in Settings (defaults to hostname)")
	noBrowser := fs.Bool("no-browser", false, "Do not automatically open the browser")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfgPath, err := config.DefaultPath()
	if err != nil {
		return err
	}

	cfg, loadErr := config.Load(cfgPath)
	if loadErr != nil {
		cfg = config.Default()
	}

	serverURL := strings.TrimRight(strings.TrimSpace(*serverFlag), "/")
	if serverURL == "" {
		serverURL = strings.TrimRight(strings.TrimSpace(cfg.ServerURL), "/")
	}
	if serverURL == "" {
		serverURL = "https://app.emmlin.com"
	}
	serverURL, err = httpclient.ValidateServerURL(serverURL)
	if err != nil {
		return err
	}

	label := strings.TrimSpace(*nameFlag)
	if label == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			label = h
		} else {
			label = "emmlin-cli"
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 11*time.Minute)
	defer cancel()

	return loginDeviceFlow(ctx, httpclient.New(15*time.Second), serverURL, label, cfgPath, cfg, !*noBrowser)
}

func loginDeviceFlow(
	ctx context.Context,
	httpClient *http.Client,
	serverURL string,
	deviceLabel string,
	cfgPath string,
	cfg config.Config,
	openBrowser bool,
) error {
	startBody, _ := json.Marshal(map[string]string{"device_label": deviceLabel})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+"/v1/auth/device/start", bytes.NewReader(startBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("contacting %s: %w", serverURL, err)
	}
	rawStart, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("device login start failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(rawStart)))
	}

	var started deviceStartResp
	if err := json.Unmarshal(rawStart, &started); err != nil {
		return fmt.Errorf("invalid server response: %w", err)
	}

	verifyURL := started.VerificationURL
	if verifyURL == "" {
		verifyURL = fmt.Sprintf("%s/connect?code=%s", serverURL, started.UserCode)
	}

	fmt.Printf("\nOpen this URL in your browser to link this CLI device:\n  %s\n\n", verifyURL)
	fmt.Printf("Device code: %s\n", started.UserCode)
	fmt.Println("Waiting for approval… (press Ctrl+C to cancel)")

	if openBrowser {
		tryOpenBrowser(verifyURL)
	}

	interval := time.Duration(started.Interval) * time.Second
	if interval < time.Second {
		interval = 2 * time.Second
	}
	deadline := time.Now().Add(time.Duration(started.ExpiresIn) * time.Second)
	if started.ExpiresIn <= 0 {
		deadline = time.Now().Add(10 * time.Minute)
	}

	pollBody, _ := json.Marshal(map[string]string{"device_code": started.DeviceCode})
	for {
		if time.Now().After(deadline) {
			return fmt.Errorf("device login expired; run `emmlin login` again")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}

		pollReq, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+"/v1/auth/device/poll", bytes.NewReader(pollBody))
		if err != nil {
			return err
		}
		pollReq.Header.Set("Content-Type", "application/json")
		pollResp, err := httpClient.Do(pollReq)
		if err != nil {
			continue
		}
		rawPoll, _ := io.ReadAll(io.LimitReader(pollResp.Body, 1<<16))
		pollResp.Body.Close()

		if pollResp.StatusCode == http.StatusAccepted {
			continue
		}
		if pollResp.StatusCode == http.StatusGone {
			return fmt.Errorf("device code expired or already used; run `emmlin login` again")
		}
		if pollResp.StatusCode != http.StatusOK {
			return fmt.Errorf("device login poll failed (%d): %s", pollResp.StatusCode, strings.TrimSpace(string(rawPoll)))
		}

		var polled devicePollResp
		if err := json.Unmarshal(rawPoll, &polled); err != nil {
			return fmt.Errorf("invalid poll response: %w", err)
		}
		if polled.Status != "approved" || strings.TrimSpace(polled.APIToken) == "" {
			continue
		}

		cfg.ServerURL = serverURL
		cfg.APIToken = strings.TrimSpace(polled.APIToken)
		if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
			return err
		}
		if err := cfg.Save(cfgPath); err != nil {
			return err
		}
		fmt.Printf("\nLinked! Saved read-only sync token to %s (mode 0600).\n", config.DisplayPath(cfgPath))
		fmt.Println("Next: sc login --local-read-only && emmlin sync")
		return nil
	}
}

func tryOpenBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	default:
		return
	}
	_ = cmd.Start()
}
