package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
)

func TestValidateAndMaskPortfolioID(t *testing.T) {
	got, err := config.ValidatePortfolioID(" AbCdEf1234567890GhIjKl ")
	if err != nil {
		t.Fatalf("expected valid portfolio ID, got err=%v", err)
	}
	if got != "AbCdEf1234567890GhIjKl" {
		t.Fatalf("unexpected normalized ID %q", got)
	}
	if masked := config.MaskPortfolioID(got); masked != "AbCd…jKl" {
		t.Fatalf("unexpected masked ID %q", masked)
	}
	if _, err := config.ValidatePortfolioID("bad id; rm -rf /"); err == nil {
		t.Fatal("expected invalid portfolio ID to fail")
	}
}

func TestRunPortfolioAddListRemove(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("EMMLIN_CONFIG", cfgPath)

	base := config.Default()
	base.APIToken = "tok_test"
	if err := base.Save(cfgPath); err != nil {
		t.Fatalf("save base config: %v", err)
	}

	// Add with flags after positional portfolio ID
	if err := runPortfolio([]string{"add", "AbCdEf1234567890GhIjKl", "--label", "Junior 1", "--kind", "junior"}); err != nil {
		t.Fatalf("portfolio add failed: %v", err)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if len(loaded.ExtraPortfolios) != 1 || loaded.ExtraPortfolios[0].Label != "Junior 1" || loaded.ExtraPortfolios[0].Kind != "junior" {
		t.Fatalf("unexpected extra portfolios: %+v", loaded.ExtraPortfolios)
	}

	// Updating same ID updates in-place instead of duplicating
	if err := runPortfolio([]string{"add", "AbCdEf1234567890GhIjKl", "--label", "Kiddo ETF", "--kind", "junior"}); err != nil {
		t.Fatalf("portfolio update failed: %v", err)
	}
	loaded, err = config.Load(cfgPath)
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if len(loaded.ExtraPortfolios) != 1 || loaded.ExtraPortfolios[0].Label != "Kiddo ETF" {
		t.Fatalf("expected updated single entry, got %+v", loaded.ExtraPortfolios)
	}

	if err := runPortfolio([]string{"list"}); err != nil {
		t.Fatalf("portfolio list failed: %v", err)
	}

	// Remove by label (case-insensitive)
	if err := runPortfolio([]string{"remove", "kiddo etf"}); err != nil {
		t.Fatalf("portfolio remove failed: %v", err)
	}
	loaded, err = config.Load(cfgPath)
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if len(loaded.ExtraPortfolios) != 0 {
		t.Fatalf("expected empty extra portfolios after remove, got %+v", loaded.ExtraPortfolios)
	}

	if err := runPortfolio([]string{"remove", "nonexistent"}); err == nil || !strings.Contains(err.Error(), "no extra portfolio") {
		t.Fatalf("expected not-found error on remove, got %v", err)
	}
}
