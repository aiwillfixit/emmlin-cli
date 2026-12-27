package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
	"github.com/aiwillfixit/emmlin-cli/internal/syncer"
)

func runStatus(_ []string) error {
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Printf("config: missing (%v)\n", err)
		fmt.Println("hint: run `emmlin login` to connect your Emmlin account")
	} else {
		fmt.Printf("config: %s\n", config.DisplayPath(path))
		fmt.Printf("server: %s\n", cfg.ServerURL)
		fmt.Printf("sync_interval: %s\n", cfg.SyncInterval)
		if cfg.LastSyncAt != nil {
			fmt.Printf("last_sync: %s\n", cfg.LastSyncAt.Local())
		} else {
			fmt.Println("last_sync: never")
		}

		if strings.TrimSpace(cfg.APIToken) == "" {
			fmt.Println("emmlin auth: not linked")
			fmt.Println("hint: run `emmlin login` to link this device")
		} else {
			sess, authErr := syncer.VerifyServerToken(cfg)
			switch {
			case authErr == nil:
				extra := sess.DisplayName
				if sess.AppVersion != "" {
					if extra != "" {
						extra += " · server " + sess.AppVersion
					} else {
						extra = "server " + sess.AppVersion
					}
				}
				if extra != "" {
					fmt.Printf("emmlin auth: ok (%s)\n", extra)
				} else {
					fmt.Println("emmlin auth: ok")
				}
			case errors.Is(authErr, syncer.ErrServerTokenInvalid):
				fmt.Println("emmlin auth: invalid or revoked")
				fmt.Println("hint: run `emmlin login` to reconnect this device")
			default:
				fmt.Printf("emmlin auth: unreachable (%v)\n", authErr)
			}
		}
	}

	client := sc.New(cfg.SCPath)
	binPath, binErr := client.BinaryPath()
	if binErr != nil {
		fmt.Printf("sc binary: missing (%v)\n", binErr)
		return nil
	}
	fmt.Printf("sc binary: %s\n", config.DisplayPath(binPath))
	if caps, capErr := client.Capabilities(); capErr == nil && caps.Version != "" {
		fmt.Printf("sc version: %s\n", formatVersion(caps.Version))
		if latestSC, outdated := checkSCUpdate(context.Background(), caps.Version, diagnosticUpdateCheckTTL); outdated {
			fmt.Printf("sc update: %s available (adds Retirement, Holdings YTD, live spreads, Wealth, performance matrix & more stable sessions)\n", latestSC)
			fmt.Printf("update: %s\n", suggestedSCUpdateCommand(binPath))
		}
	}

	who, err := client.Identity()
	if err != nil {
		switch {
		case errors.Is(err, sc.ErrMacLocked):
			fmt.Println("sc session: locked (macOS Secure Enclave / Keychain unavailable)")
			fmt.Println("hint: unlock your Mac and try again")
		case errors.Is(err, sc.ErrNotLoggedIn):
			fmt.Println("sc session: not logged in")
			fmt.Println("hint: run `sc login --local-read-only`")
		default:
			fmt.Printf("sc session: unavailable (%v)\n", err)
			fmt.Println("hint: run `sc login --local-read-only`")
		}
		return nil
	}
	fmt.Printf("sc session: ok (%s)\n", who.Label)
	switch {
	case who.LocalReadOnly != nil && *who.LocalReadOnly:
		fmt.Println("sc mode: local read-only")
	case who.LocalReadOnly != nil:
		fmt.Println("sc mode: orders allowed on this session (recommended: `sc login --local-read-only`)")
	}
	return nil
}
