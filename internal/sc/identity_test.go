package sc

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseIdentityUsesPersonOverviewAndMasksLabel(t *testing.T) {
	raw := json.RawMessage(`{
		"ok": true,
		"data": {
			"result": {
				"personOverview": {
					"id": "AbCd1234EfGh5678IjKl90",
					"personalDetails": {
						"firstName": "Max",
						"lastName": "Mustermann"
					}
				}
			},
			"session": {
				"local_read_only": true
			}
		}
	}`)

	id, err := parseIdentity(raw)
	if err != nil {
		t.Fatalf("parseIdentity failed: %v", err)
	}
	if id.PersonID != "AbCd1234EfGh5678IjKl90" {
		t.Fatalf("unexpected person ID: %q", id.PersonID)
	}
	if id.LocalReadOnly == nil || !*id.LocalReadOnly {
		t.Fatalf("expected LocalReadOnly=true")
	}
	if strings.Contains(id.Label, "Max") || strings.Contains(id.Label, "Mustermann") {
		t.Fatalf("label must never expose real name: %q", id.Label)
	}
	if strings.Contains(id.Label, "AbCd") || strings.Contains(id.Label, "Kl90") {
		t.Fatalf("label must never expose raw Scalable person ID substrings: %q", id.Label)
	}
	if id.Label != "authenticated" {
		t.Fatalf("expected neutral label \"authenticated\", got: %q", id.Label)
	}

	h1 := hashIdentifier("person", id.PersonID)
	h2 := hashIdentifier("portfolio", id.PersonID)
	if len(h1) != 64 || h1 == h2 || strings.Contains(h1, "AbCd") {
		t.Fatalf("expected 64-char domain-separated SHA-256 hashes, got %q and %q", h1, h2)
	}
}

func TestParsePortfolioID(t *testing.T) {
	raw := json.RawMessage(`{
		"ok": true,
		"data": {
			"portfolios": [{"portfolio_id": "PORTFOLIO_FALLBACK_001"}],
			"resolution": {"auto_resolved_portfolio_id": "PORTFOLIO_RESOLVED_999"}
		}
	}`)
	if got := parsePortfolioID(raw); got != "PORTFOLIO_RESOLVED_999" {
		t.Fatalf("expected auto_resolved_portfolio_id, got %q", got)
	}

	fallback := json.RawMessage(`{
		"ok": true,
		"data": {
			"portfolios": [{"portfolio_id": "PORTFOLIO_FALLBACK_001"}]
		}
	}`)
	if got := parsePortfolioID(fallback); got != "PORTFOLIO_FALLBACK_001" {
		t.Fatalf("expected fallback portfolio_id, got %q", got)
	}
}

func TestWatchlistISINsDeduplicatesAndFilters(t *testing.T) {
	raw := json.RawMessage(`{
		"ok": true,
		"data": {
			"result": {
				"items": [
					{"isin": "US67066G1040", "name": "NVIDIA"},
					{"instrument": {"isin": "DE0007164600"}, "name": "SAP"},
					{"isin": "US67066G1040", "name": "NVIDIA dup"},
					{"isin": "INVALID", "name": "Bad"}
				]
			}
		}
	}`)
	got := WatchlistISINs(raw)
	if len(got) != 2 || got[0] != "US67066G1040" || got[1] != "DE0007164600" {
		t.Fatalf("unexpected watchlist ISINs: %v", got)
	}
}
