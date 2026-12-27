package cli

import (
	"fmt"
	"strings"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
)

const maxExtraPortfolios = 10

func runPortfolio(args []string) error {
	if len(args) == 0 {
		return runPortfolioList()
	}
	switch args[0] {
	case "add":
		return runPortfolioAdd(args[1:])
	case "list", "ls":
		return runPortfolioList()
	case "remove", "rm", "delete":
		return runPortfolioRemove(args[1:])
	case "help", "-h", "--help":
		printPortfolioHelp()
		return nil
	default:
		printPortfolioHelp()
		return fmt.Errorf("unknown portfolio subcommand %q (use: add, list, remove)", args[0])
	}
}

func printPortfolioHelp() {
	fmt.Println(strings.TrimSpace(`
emmlin portfolio — manage additional read-only broker portfolios (e.g. Scalable Junior depots)

Usage:
  emmlin portfolio add <PORTFOLIO_ID> [--label "Junior 1"] [--kind junior|broker]
  emmlin portfolio list
  emmlin portfolio remove <PORTFOLIO_ID_OR_LABEL>

How to find a Junior depot's portfolioId:
  1. Open the Scalable web app and switch to the Junior depot.
  2. Copy the value after '?portfolioId=' in the browser URL.
  3. Run: emmlin portfolio add <PORTFOLIO_ID> --label "Junior 1" --kind junior
  4. Run: emmlin sync

Privacy: raw portfolio IDs stay strictly local (0600 in ~/.config/emmlin/config.yaml)
and are SHA-256 hashed on your machine before uploading.
`))
}

func parsePortfolioAddArgs(args []string) (rawID, label, kind string, err error) {
	kind = "junior"
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--label" || arg == "-l":
			if i+1 >= len(args) {
				return "", "", "", fmt.Errorf("missing value for %s", arg)
			}
			i++
			label = args[i]
		case strings.HasPrefix(arg, "--label="):
			label = strings.TrimPrefix(arg, "--label=")
		case arg == "--kind" || arg == "-k":
			if i+1 >= len(args) {
				return "", "", "", fmt.Errorf("missing value for %s", arg)
			}
			i++
			kind = args[i]
		case strings.HasPrefix(arg, "--kind="):
			kind = strings.TrimPrefix(arg, "--kind=")
		case strings.HasPrefix(arg, "-"):
			return "", "", "", fmt.Errorf("unknown flag %q", arg)
		default:
			if rawID != "" {
				return "", "", "", fmt.Errorf("unexpected extra argument %q", arg)
			}
			rawID = arg
		}
	}
	if strings.TrimSpace(rawID) == "" {
		return "", "", "", fmt.Errorf("portfolio ID is required (usage: emmlin portfolio add <PORTFOLIO_ID> --label \"Junior 1\" --kind junior)")
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "junior" && kind != "broker" {
		return "", "", "", fmt.Errorf("invalid kind %q (must be 'junior' or 'broker')", kind)
	}
	label = strings.TrimSpace(label)
	if len(label) > 40 {
		label = label[:40]
	}
	if label == "" {
		if kind == "junior" {
			label = "Junior-Depot"
		} else {
			label = "Zweitdepot"
		}
	}
	return rawID, label, kind, nil
}

func runPortfolioAdd(args []string) error {
	rawID, label, kind, err := parsePortfolioAddArgs(args)
	if err != nil {
		return err
	}
	id, err := config.ValidatePortfolioID(rawID)
	if err != nil {
		return err
	}

	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return fmt.Errorf("load config %s: %w (run `emmlin login` first)", config.DisplayPath(path), err)
	}

	updated := false
	for i := range cfg.ExtraPortfolios {
		if cfg.ExtraPortfolios[i].ID == id {
			cfg.ExtraPortfolios[i].Label = label
			cfg.ExtraPortfolios[i].Kind = kind
			updated = true
			break
		}
	}
	if !updated {
		if len(cfg.ExtraPortfolios) >= maxExtraPortfolios {
			return fmt.Errorf("maximum of %d extra portfolios reached", maxExtraPortfolios)
		}
		cfg.ExtraPortfolios = append(cfg.ExtraPortfolios, config.ExtraPortfolio{
			ID:    id,
			Label: label,
			Kind:  kind,
		})
	}
	if err := cfg.Save(path); err != nil {
		return err
	}

	action := "added"
	if updated {
		action = "updated"
	}
	fmt.Printf("portfolio %s: %s (%s, id %s)\n", action, label, kind, config.MaskPortfolioID(id))
	fmt.Println("Run 'emmlin sync' to upload this portfolio (the raw ID is SHA-256 hashed locally and never sent to Emmlin).")
	return nil
}

func runPortfolioList() error {
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	if len(cfg.ExtraPortfolios) == 0 {
		fmt.Println("no extra portfolios configured")
		fmt.Println("hint: emmlin portfolio add <PORTFOLIO_ID> --label \"Junior 1\" --kind junior")
		return nil
	}
	for _, ep := range cfg.ExtraPortfolios {
		kind := strings.TrimSpace(ep.Kind)
		if kind == "" {
			kind = "junior"
		}
		fmt.Printf("- %s (%s, id %s)\n", ep.Label, kind, config.MaskPortfolioID(ep.ID))
	}
	return nil
}

func runPortfolioRemove(args []string) error {
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		return fmt.Errorf("usage: emmlin portfolio remove <PORTFOLIO_ID_OR_LABEL>")
	}
	target := strings.TrimSpace(args[0])

	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}

	var kept []config.ExtraPortfolio
	var removed []config.ExtraPortfolio
	for _, ep := range cfg.ExtraPortfolios {
		if ep.ID == target || strings.EqualFold(strings.TrimSpace(ep.Label), target) {
			removed = append(removed, ep)
			continue
		}
		kept = append(kept, ep)
	}
	if len(removed) == 0 {
		return fmt.Errorf("no extra portfolio matching %q", target)
	}
	cfg.ExtraPortfolios = kept
	if err := cfg.Save(path); err != nil {
		return err
	}
	for _, ep := range removed {
		fmt.Printf("removed portfolio: %s (id %s)\n", ep.Label, config.MaskPortfolioID(ep.ID))
	}
	return nil
}
