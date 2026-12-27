package cli

import (
	"fmt"
	"strings"
)

// Execute dispatches emmlin subcommands.
func Execute(args []string) error {
	if len(args) == 0 {
		printHelp()
		return nil
	}

	var err error
	switch args[0] {
	case "help", "-h", "--help":
		printHelp()
		maybeNotifyUpdate()
		return nil
	case "version", "-v", "--version":
		err = runVersion()
		maybeNotifyUpdateWithTTL(diagnosticUpdateCheckTTL)
		return err
	case "update":
		return runUpdate()
	case "init":
		err = runInit(args[1:])
	case "login":
		err = runLogin(args[1:])
	case "status":
		err = runStatus(args[1:])
		if err == nil {
			maybeNotifyUpdateWithTTL(diagnosticUpdateCheckTTL)
		}
		return err
	case "sync":
		err = runSync(args[1:])
		if err == nil {
			maybeNotifySCUpdate(loadConfiguredSCPath(), updateCheckTTL)
		}
	case "portfolio":
		err = runPortfolio(args[1:])
	case "candles":
		err = runCandles(args[1:])
	case "serve":
		return runServe(args[1:])
	case "autostart":
		err = runAutostart(args[1:])
	default:
		return fmt.Errorf("unknown command %q (try: emmlin help)", args[0])
	}
	if err == nil {
		maybeNotifyUpdate()
	}
	return err
}

func printHelp() {
	fmt.Println(strings.TrimSpace(`
emmlin — read-only Scalable companion agent (https://app.emmlin.com)

Usage:
  emmlin login             Link this CLI to your Emmlin account via browser
  emmlin init              Create local config manually
  emmlin status            Show sc session + last sync
  emmlin sync              Pull broker data and upload to server
  emmlin portfolio         Manage extra read-only portfolios (e.g. Junior depots)
  emmlin candles <ISIN>    Fetch and upload candlesticks for a single ISIN
  emmlin serve [--live]    Run periodic sync daemon in foreground (optional --live remote trigger)
  emmlin autostart         Manage background sync (scheduled timer or opt-in --live daemon)
  emmlin version           Show installed version
  emmlin update            Check for newer releases and show update command
  emmlin help              Show this help

Requires official Scalable CLI (sc) on PATH and sc login --local-read-only.
`))
}
