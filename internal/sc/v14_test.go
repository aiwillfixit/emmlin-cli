package sc

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestClassifySCErrorRefreshRetryable(t *testing.T) {
	// Structured JSON code refresh_retryable must NOT be misclassified as ErrNotLoggedIn.
	err := classifySCErrorWithCode([]string{"whoami"}, "refresh_retryable", "Session token refresh failed due to DNS resolution; retry later.", nil)
	if !errors.Is(err, ErrRefreshRetryable) {
		t.Fatalf("expected ErrRefreshRetryable, got: %v", err)
	}
	if errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("refresh_retryable must not be classified as ErrNotLoggedIn: %v", err)
	}

	// Text fallback containing refresh_retryable
	err2 := classifySCErrorWithCode([]string{"broker", "overview"}, "", "error: refresh_retryable (network unreachable)", nil)
	if !errors.Is(err2, ErrRefreshRetryable) {
		t.Fatalf("expected ErrRefreshRetryable from message, got: %v", err2)
	}
}

func TestNormalizeTargetBinaryWindowsSafety(t *testing.T) {
	cases := []struct {
		configured string
		goos       string
		want       string
	}{
		{"sc", "windows", "scalable-cli.exe"},
		{"SC.EXE", "windows", "scalable-cli.exe"},
		{"", "windows", "scalable-cli.exe"},
		{`C:\tools\sc.exe`, "windows", `C:\tools\sc.exe`},
		{"scalable-cli.exe", "windows", "scalable-cli.exe"},
		{"sc", "darwin", "sc"},
		{"", "linux", "sc"},
	}
	for _, tc := range cases {
		got := normalizeTargetBinary(tc.configured, tc.goos)
		if got != tc.want {
			t.Errorf("normalizeTargetBinary(%q, %q) = %q, want %q", tc.configured, tc.goos, got, tc.want)
		}
	}
}

func TestExtractQuoteItemsAndErrorDetails(t *testing.T) {
	env := json.RawMessage(`{"data":{"items":[{"isin":"US0378331005","status":"ok","quote":{"mid_price":"200.50","bid_price":"200.40","ask_price":"200.60"}}]}}`)
	items := extractQuoteItems(env)
	if len(items) != 1 {
		t.Fatalf("expected 1 quote item, got %d", len(items))
	}
	if !strings.Contains(string(items[0]), `"US0378331005"`) {
		t.Fatalf("unexpected quote item: %s", string(items[0]))
	}

	code, msg := errorDetails([]byte(`{"error":{"code":"refresh_retryable","message":"try again"}}`))
	if code != "refresh_retryable" || msg != "try again" {
		t.Fatalf("unexpected errorDetails: code=%q msg=%q", code, msg)
	}
}

func TestProjectWealthEntryHashesAndStripsRawID(t *testing.T) {
	invested := true
	meta := wealthPortfolioMeta{
		PortfolioID:   "raw-wealth-id-12345",
		DisplayName:   "Global Portfolio",
		PortfolioType: "BROKER_MANAGED",
		Invested:      &invested,
	}
	rawOverview := json.RawMessage(`{
		"data": {
			"portfolio_id": "raw-wealth-id-12345",
			"id": "raw-wealth-id-12345",
			"valuation_status": "available",
			"valuation": "12345.67",
			"time_weighted_return": "0.085"
		}
	}`)
	entry := projectWealthEntry(meta, rawOverview)
	hash, _ := entry["portfolio_id_hash"].(string)
	if len(hash) != 64 {
		t.Fatalf("expected 64-char sha256 hex hash, got %q", hash)
	}
	encoded, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if strings.Contains(string(encoded), "raw-wealth-id-12345") {
		t.Fatalf("raw wealth portfolio_id leaked into output: %s", string(encoded))
	}
	ov, _ := entry["overview"].(map[string]any)
	if _, hasID := ov["portfolio_id"]; hasID {
		t.Fatalf("overview still contains portfolio_id")
	}
}

func TestUnwrapDataEnvelopeAndHasNonNullMatrix(t *testing.T) {
	wrapped := json.RawMessage(`{"data":{"isin":"US0378331005","source":"CONSOLIDATED","matrix":{"currency":"EUR","performances":[]}}}`)
	data := unwrapDataEnvelope(wrapped)
	if !hasNonNullMatrix(data) {
		t.Fatalf("expected non-null matrix for %s", string(data))
	}
	nullMatrix := json.RawMessage(`{"isin":"US0378331005","source":"CONSOLIDATED","matrix":null}`)
	if hasNonNullMatrix(nullMatrix) {
		t.Fatalf("expected null matrix to return false")
	}
}

func TestParseCapabilities(t *testing.T) {
	v13, err := parseCapabilities([]byte(`{"version":"1.3.0","commands":["whoami","broker.holdings","broker.quote","capabilities"]}`))
	if err != nil {
		t.Fatalf("parseCapabilities v1.3.0 failed: %v", err)
	}
	if v13.Version != "1.3.0" {
		t.Fatalf("expected version 1.3.0, got %q", v13.Version)
	}
	if v13.Has("quotes") || v13.Has("wealth.portfolios") || v13.Has("wealth.overview") || v13.Has("broker.performance-matrix") {
		t.Fatalf("v1.3.0 capabilities must not report v1.4.0 commands")
	}
	if !v13.Has("broker.holdings") {
		t.Fatalf("expected v1.3.0 to report broker.holdings")
	}

	v14, err := parseCapabilities([]byte(`{"version":"1.4.0","commands":["quotes","wealth.portfolios","wealth.overview","broker.performance-matrix"]}`))
	if err != nil {
		t.Fatalf("parseCapabilities v1.4.0 failed: %v", err)
	}
	if v14.Version != "1.4.0" {
		t.Fatalf("expected version 1.4.0, got %q", v14.Version)
	}
	for _, cmd := range []string{"quotes", "wealth.portfolios", "wealth.overview", "broker.performance-matrix"} {
		if !v14.Has(cmd) {
			t.Fatalf("expected v1.4.0 to report %s", cmd)
		}
	}

	enveloped, err := parseCapabilities([]byte(`{"data":{"version":"1.4.0","commands":["quotes","broker.performance-matrix"]}}`))
	if err != nil {
		t.Fatalf("parseCapabilities enveloped failed: %v", err)
	}
	if enveloped.Version != "1.4.0" || !enveloped.Has("quotes") || !enveloped.Has("broker.performance-matrix") {
		t.Fatalf("unexpected enveloped capabilities: %+v", enveloped)
	}
}

func TestParseVersionString(t *testing.T) {
	if got := parseVersionString("sc 1.3.0"); got != "1.3.0" {
		t.Fatalf("expected 1.3.0, got %q", got)
	}
	if got := parseVersionString("scalable-cli v1.4.0-rc1\n"); got != "1.4.0-rc1" {
		t.Fatalf("expected 1.4.0-rc1, got %q", got)
	}
}

func TestClassifySCErrorBackendGraphQL(t *testing.T) {
	err := classifySCErrorWithCode([]string{"broker", "overview"}, "backend_graphql_error", "GraphQL INTERNAL_SERVER_ERROR", nil)
	if !errors.Is(err, ErrBackendGraphQL) {
		t.Fatalf("expected ErrBackendGraphQL, got: %v", err)
	}
	if errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("backend_graphql_error must not be classified as ErrNotLoggedIn: %v", err)
	}

	err2 := classifySCErrorWithCode([]string{"broker", "holdings"}, "", "error: backend_graphql_error (try later)", nil)
	if !errors.Is(err2, ErrBackendGraphQL) {
		t.Fatalf("expected ErrBackendGraphQL from message, got: %v", err2)
	}
}

func TestProjectRetirementEntryHashesAndStripsRawID(t *testing.T) {
	raw := json.RawMessage(`{
		"status": "overview",
		"account": {
			"product_id": "raw-ret-id-99999",
			"id": "raw-ret-id-99999",
			"display_name": "Standard Retirement",
			"product_type": "STANDARD_RETIREMENT",
			"account_opening_status": "ACCOUNT_OPENED",
			"state": "INVESTED"
		},
		"total_value_including_cash": {"value": "15000.50", "currency_iso_code": "EUR", "source_updated_at": "2026-12-27T10:00:00Z"},
		"invested_value": {"value": "14000.00", "currency_iso_code": "EUR", "source_updated_at": "2026-12-27T10:00:00Z"},
		"cash_balance": "1000.50",
		"returns": [{"timeframe": "YEAR_TO_DATE", "absolute_return": "1200.00", "relative_return": "0.087"}],
		"withdrawal_plan": {"phase": "ACCUMULATION", "payout_start": "2055-01", "payout_end": "2075-01"}
	}`)
	entry := projectRetirementEntry(raw)
	hash, _ := entry["product_id_hash"].(string)
	if len(hash) != 64 {
		t.Fatalf("expected 64-char sha256 hex hash, got %q", hash)
	}
	encoded, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if strings.Contains(string(encoded), "raw-ret-id-99999") {
		t.Fatalf("raw retirement product_id leaked into output: %s", string(encoded))
	}
	if entry["display_name"] != "Standard Retirement" || entry["product_type"] != "STANDARD_RETIREMENT" {
		t.Fatalf("expected promoted account metadata, got: %+v", entry)
	}
}

func TestVersionAtLeast(t *testing.T) {
	cases := []struct {
		raw   string
		major int
		minor int
		want  bool
	}{
		{"1.5.0", 1, 5, true},
		{"v1.5.1", 1, 5, true},
		{"2.0.0", 1, 5, true},
		{"1.4.0", 1, 5, false},
		{"v1.3.0-rc1", 1, 5, false},
		{"", 1, 5, false},
	}
	for _, tc := range cases {
		if got := versionAtLeast(tc.raw, tc.major, tc.minor); got != tc.want {
			t.Errorf("versionAtLeast(%q, %d, %d) = %v, want %v", tc.raw, tc.major, tc.minor, got, tc.want)
		}
	}
}

func TestWithPortfolioIDAndHashPortfolioID(t *testing.T) {
	base := New("sc")
	sub := base.WithPortfolioID("AbCdEf1234567890GhIjKl")
	args := sub.brokerArgs("holdings", "--include-year-to-date")
	got := strings.Join(args, " ")
	want := "broker holdings --include-year-to-date --portfolio-id AbCdEf1234567890GhIjKl"
	if got != want {
		t.Fatalf("brokerArgs = %q, want %q", got, want)
	}
	if base.PortfolioIDOverride != "" {
		t.Fatalf("WithPortfolioID must not mutate parent client")
	}
	hash := HashPortfolioID("AbCdEf1234567890GhIjKl")
	if len(hash) != 64 || strings.Contains(hash, "AbCdEf1234567890GhIjKl") {
		t.Fatalf("unexpected portfolio hash %q", hash)
	}
}
