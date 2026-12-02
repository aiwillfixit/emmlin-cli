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

	switch args[0] {
	case "help", "-h", "--help":
		printHelp()
		return nil
	case "init":
		return runInit(args[1:])
	case "login":
		return runLogin(args[1:])
	case "status":
		return runStatus(args[1:])
	case "sync":
		return runSync(args[1:])
	case "serve":
		return runServe(args[1:])
	case "autostart":
		return runAutostart(args[1:])
	default:
		return fmt.Errorf("unknown command %q (try: emmlin help)", args[0])
	}
}

func printHelp() {
	fmt.Println(strings.TrimSpace(`
emmlin — read-only Scalable companion agent (https://app.emmlin.com)

Usage:
  emmlin login             Link this CLI to your Emmlin account via browser
  emmlin init              Create local config manually
  emmlin status            Show sc session + last sync
  emmlin sync              Pull broker data and upload to server
  emmlin serve             Run periodic sync daemon in foreground
  emmlin autostart         Manage background periodic sync (launchd / systemd)
  emmlin help              Show this help

Requires official Scalable CLI (sc) on PATH and sc login --local-read-only.
`))
}
