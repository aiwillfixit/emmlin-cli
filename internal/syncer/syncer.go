package syncer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/httpclient"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
)

// ErrServerTokenInvalid indicates the configured Emmlin api_token was rejected (401/403).
var ErrServerTokenInvalid = errors.New("emmlin api_token invalid or revoked")

// ServerSession summarizes the authenticated Emmlin account returned by GET /v1/auth/session.
type ServerSession struct {
	Authenticated bool
	DisplayName   string
	AppVersion    string
}

// VerifyServerToken checks GET /v1/auth/session with the configured api_token before
// spending Scalable API calls.
func VerifyServerToken(cfg config.Config) (ServerSession, error) {
	baseURL, err := httpclient.ValidateServerURL(cfg.ServerURL)
	if err != nil {
		return ServerSession{}, err
	}
	if strings.TrimSpace(cfg.APIToken) == "" {
		return ServerSession{}, fmt.Errorf("%w: no api_token configured (run `emmlin login`)", ErrServerTokenInvalid)
	}
	req, err := http.NewRequest(http.MethodGet, baseURL+"/v1/auth/session", nil)
	if err != nil {
		return ServerSession{}, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIToken)

	resp, err := httpclient.New(10 * time.Second).Do(req)
	if err != nil {
		return ServerSession{}, fmt.Errorf("cannot reach %s: %w", baseURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ServerSession{}, fmt.Errorf(
			"%w (%s) — run `emmlin login` to link this device again",
			ErrServerTokenInvalid,
			resp.Status,
		)
	}
	if resp.StatusCode >= 300 {
		return ServerSession{}, fmt.Errorf("server returned %s on /v1/auth/session", resp.Status)
	}

	var parsed struct {
		Authenticated bool   `json:"authenticated"`
		AppVersion    string `json:"app_version"`
		User          struct {
			DisplayName string `json:"display_name"`
		} `json:"user"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return ServerSession{}, fmt.Errorf("invalid session response from %s: %w", baseURL, err)
	}
	if !parsed.Authenticated {
		return ServerSession{}, fmt.Errorf("%w — run `emmlin login` to link this device again", ErrServerTokenInvalid)
	}
	return ServerSession{
		Authenticated: true,
		DisplayName:   strings.TrimSpace(parsed.User.DisplayName),
		AppVersion:    strings.TrimSpace(parsed.AppVersion),
	}, nil
}

type Result struct {
	Holdings     int
	Transactions int
	Uploaded     bool
}

// Reporter receives live step progress during a sync run.
type Reporter interface {
	Update(msg string)
	Done(msg string)
	Fail(msg string)
}

type noopReporter struct{}

func (noopReporter) Update(string) {}
func (noopReporter) Done(string)   {}
func (noopReporter) Fail(string)   {}

type payload struct {
	SyncedAt            time.Time          `json:"synced_at"`
	PortfolioKey        string             `json:"portfolio_key,omitempty"`
	PortfolioLabel      string             `json:"portfolio_label,omitempty"`
	PortfolioKind       string             `json:"portfolio_kind,omitempty"`
	BrokerIdentity      *sc.BrokerIdentity `json:"broker_identity,omitempty"`
	Overview       json.RawMessage    `json:"overview,omitempty"`
	Cash           json.RawMessage    `json:"cash_breakdown,omitempty"`
	Holdings       json.RawMessage    `json:"holdings,omitempty"`
	Transactions   json.RawMessage    `json:"transactions,omitempty"`
	Chart          json.RawMessage    `json:"chart,omitempty"`
	Candles        json.RawMessage    `json:"candlesticks,omitempty"`
	Overnight           json.RawMessage    `json:"overnight,omitempty"`
	SavingsPlans        json.RawMessage    `json:"savings_plans,omitempty"`
	Watchlist           json.RawMessage    `json:"watchlist,omitempty"`
	Quotes              json.RawMessage    `json:"quotes,omitempty"`
	Wealth              json.RawMessage    `json:"wealth,omitempty"`
	Retirement          json.RawMessage    `json:"retirement,omitempty"`
	PerformanceMatrices json.RawMessage    `json:"performance_matrices,omitempty"`
}

func Run(cfg config.Config, client *sc.Client) (Result, error) {
	return RunWithProgress(cfg, client, nil)
}

func RunWithProgress(cfg config.Config, client *sc.Client, rep Reporter) (Result, error) {
	var result Result
	if rep == nil {
		rep = noopReporter{}
	}
	prevProgress := client.OnProgress
	client.OnProgress = rep.Update
	defer func() {
		client.OnProgress = prevProgress
	}()

	// Pre-flight check: verify Emmlin API token before spending Scalable API calls
	if strings.TrimSpace(cfg.ServerURL) != "" && strings.TrimSpace(cfg.APIToken) != "" {
		rep.Update(fmt.Sprintf("Verifying Emmlin token with %s…", cfg.ServerURL))
		if _, err := VerifyServerToken(cfg); err != nil {
			if errors.Is(err, ErrServerTokenInvalid) {
				rep.Fail("Emmlin API token invalid or revoked — run `emmlin login`")
			} else {
				rep.Fail(fmt.Sprintf("Cannot reach %s", cfg.ServerURL))
			}
			return result, err
		}
	}

	rep.Update("Checking Scalable CLI (sc) session…")
	ident, identErr := client.Identity()
	if identErr != nil {
		switch {
		case errors.Is(identErr, sc.ErrBinaryNotFound):
			rep.Fail("Scalable CLI (sc) not found — install `sc` or set `sc_path` in config.yaml")
		case errors.Is(identErr, sc.ErrMacLocked):
			rep.Fail("Mac is locked (Secure Enclave unavailable) — unlock your Mac and retry")
		case errors.Is(identErr, sc.ErrRefreshRetryable):
			rep.Fail("Scalable session refresh temporarily unavailable (network/keyring) — will retry")
		case errors.Is(identErr, sc.ErrNotLoggedIn):
			rep.Fail("Scalable CLI (sc) not logged in — run `sc login --local-read-only`")
		default:
			rep.Fail(fmt.Sprintf("Scalable CLI (sc) session unavailable: %v", identErr))
		}
		return result, identErr
	}
	modeTag := ""
	if ident.LocalReadOnly != nil && *ident.LocalReadOnly {
		modeTag = " · local read-only"
	} else if ident.LocalReadOnly != nil {
		modeTag = " · warning: not in --local-read-only mode"
	}
	brokerID := client.BrokerIdentityFrom(ident)
	rep.Done(fmt.Sprintf("Scalable CLI (sc) ready (%s%s)", ident.Label, modeTag))

	rep.Update("Fetching overview, cash & holdings…")
	overview, err := client.Overview()
	if err != nil {
		rep.Fail("Fetching overview failed")
		return result, err
	}
	cash, err := client.CashBreakdown()
	if err != nil {
		rep.Fail("Fetching cash breakdown failed")
		return result, err
	}
	holdings, err := client.Holdings()
	if err != nil {
		rep.Fail("Fetching holdings failed")
		return result, err
	}
	result.Holdings = countArray(holdings, "holdings", "data")
	rep.Done(fmt.Sprintf("Portfolio loaded (%d holdings)", result.Holdings))

	// These are small. Fetch them before the order-detail burst, which can hit the broker rate limit.
	rep.Update("Fetching portfolio chart, overnight, savings plans & watchlist…")
	chart, chartErr := client.PortfolioChart("max")
	if chartErr != nil {
		chart = nil
	}
	overnight, overnightErr := client.Overnight()
	if overnightErr != nil {
		overnight = nil
	}
	plans, plansErr := client.SavingsPlans()
	if plansErr != nil {
		plans = nil
	}
	watchlist, watchlistErr := client.Watchlist()
	if watchlistErr != nil {
		watchlist = nil
	}
	wealth, wealthErr := client.Wealth()
	if wealthErr != nil {
		wealth = nil
	}
	retirement, retErr := client.Retirement()
	if retErr != nil {
		retirement = nil
	}
	watchlistIsins := sc.WatchlistISINs(watchlist)
	rep.Done(fmt.Sprintf("History, overnight, savings plans & watchlist loaded (%d watchlist)", len(watchlistIsins)))

	// Fetch transactions before optional candlestick refreshes so a broker rate limit on candles
	// can never abort the core portfolio sync.
	rep.Update("Fetching transactions…")
	txs, err := client.Transactions()
	if err != nil {
		rep.Fail("Fetching transactions failed")
		return result, err
	}
	result.Transactions = countArray(txs, "transactions", "data")
	rep.Done(fmt.Sprintf("Transactions loaded (%d items)", result.Transactions))

	holdingIsins := sc.HoldingISINs(holdings)
	isins := mergeUniqueISINs(holdingIsins, watchlistIsins)
	quotes, quotesErr := client.Quotes(isins)
	if quotesErr != nil {
		quotes = nil
	}
	perfMatrices, perfErr := client.PerformanceMatrices(holdingIsins)
	if perfErr != nil {
		perfMatrices = nil
	}
	byTimeframe := map[string][]string{
		"three_months": isins,
		"one_year":     isins,
		"max":          isins,
	}
	if cfg.ServerURL != "" && cfg.APIToken != "" && len(isins) > 0 {
		rep.Update(fmt.Sprintf("Checking needed candlesticks for %d instruments…", len(isins)))
		for _, tf := range []string{"three_months", "one_year", "max"} {
			includeBench := tf == "one_year" || tf == "max"
			if remoteNeeded, ok := fetchNeededCandles(cfg, isins, tf, includeBench); ok {
				byTimeframe[tf] = remoteNeeded
			}
		}
	}
	totalNeeded := len(byTimeframe["three_months"]) + len(byTimeframe["one_year"]) + len(byTimeframe["max"])
	if totalNeeded > 0 {
		rep.Update(fmt.Sprintf("Fetching candlesticks (%d series needed)…", totalNeeded))
	}
	candles, candlesErr := client.CandlesForTimeframes(byTimeframe)
	if candlesErr != nil {
		candles = nil
	}
	if totalNeeded == 0 {
		rep.Done("Candlesticks up to date (server cache fresh)")
	} else {
		rep.Done(fmt.Sprintf("Candlesticks ready (%d series checked)", totalNeeded))
	}

	body := payload{
		SyncedAt:       time.Now().UTC(),
		BrokerIdentity: brokerID,
		Overview:       overview,
		Cash:           cash,
		Holdings:       holdings,
		Transactions:   txs,
		Chart:          chart,
		Candles:        candles,
		Overnight:           overnight,
		SavingsPlans:        plans,
		Watchlist:           watchlist,
		Quotes:              quotes,
		Wealth:              wealth,
		Retirement:          retirement,
		PerformanceMatrices: perfMatrices,
	}

	if cfg.ServerURL == "" || cfg.APIToken == "" {
		// Local dry-run: sc worked, nothing uploaded yet.
		rep.Done("Dry-run complete (no server_url/api_token configured)")
		return result, nil
	}

	rep.Update(fmt.Sprintf("Uploading snapshot to %s…", cfg.ServerURL))
	uploadStart := time.Now()
	if err := upload(cfg, body); err != nil {
		rep.Fail(fmt.Sprintf("Upload to %s failed", cfg.ServerURL))
		return result, err
	}
	result.Uploaded = true
	rep.Done(fmt.Sprintf("Uploaded to %s (%.1fs)", cfg.ServerURL, time.Since(uploadStart).Seconds()))

	seenMarketIsins := map[string]bool{}
	for _, isin := range isins {
		seenMarketIsins[isin] = true
	}
	for idx, ep := range cfg.ExtraPortfolios {
		if idx >= 10 {
			break
		}
		epID, idErr := config.ValidatePortfolioID(ep.ID)
		if idErr != nil {
			rep.Fail(fmt.Sprintf("Skipping extra portfolio %q: %v", ep.Label, idErr))
			continue
		}
		epLabel := strings.TrimSpace(ep.Label)
		if epLabel == "" {
			epLabel = "Junior-Depot"
		}
		epKind := strings.ToLower(strings.TrimSpace(ep.Kind))
		if epKind != "broker" {
			epKind = "junior"
		}

		subClient := client.WithPortfolioID(epID)
		rep.Update(fmt.Sprintf("Syncing extra portfolio %q…", epLabel))
		subOverview, subOvErr := subClient.Overview()
		if subOvErr != nil {
			rep.Fail(fmt.Sprintf("Extra portfolio %q overview failed: %v", epLabel, subOvErr))
			continue
		}
		subCash, subCashErr := subClient.CashBreakdown()
		if subCashErr != nil {
			subCash = nil
		}
		subHoldings, subHoldErr := subClient.Holdings()
		if subHoldErr != nil {
			rep.Fail(fmt.Sprintf("Extra portfolio %q holdings failed: %v", epLabel, subHoldErr))
			continue
		}
		subChart, subChartErr := subClient.PortfolioChart("max")
		if subChartErr != nil {
			subChart = nil
		}
		subPlans, subPlansErr := subClient.SavingsPlans()
		if subPlansErr != nil {
			subPlans = nil
		}
		subWatchlist, subWlErr := subClient.Watchlist()
		if subWlErr != nil {
			subWatchlist = nil
		}
		subTxs, subTxErr := subClient.Transactions()
		if subTxErr != nil {
			rep.Fail(fmt.Sprintf("Extra portfolio %q transactions failed: %v", epLabel, subTxErr))
			continue
		}

		subHoldingIsins := sc.HoldingISINs(subHoldings)
		subWlIsins := sc.WatchlistISINs(subWatchlist)
		subIsins := mergeUniqueISINs(subHoldingIsins, subWlIsins)

		subQuotes, subQuotesErr := subClient.Quotes(subIsins)
		if subQuotesErr != nil {
			subQuotes = nil
		}
		var freshPerfIsins []string
		var freshCandleIsins []string
		for _, isin := range subHoldingIsins {
			if !seenMarketIsins[isin] {
				freshPerfIsins = append(freshPerfIsins, isin)
			}
		}
		for _, isin := range subIsins {
			if !seenMarketIsins[isin] {
				freshCandleIsins = append(freshCandleIsins, isin)
				seenMarketIsins[isin] = true
			}
		}
		var subPerf json.RawMessage
		if len(freshPerfIsins) > 0 {
			if pm, pmErr := subClient.PerformanceMatrices(freshPerfIsins); pmErr == nil {
				subPerf = pm
			}
		}
		var subCandles json.RawMessage
		if len(freshCandleIsins) > 0 {
			subTf := map[string][]string{
				"three_months": freshCandleIsins,
				"one_year":     freshCandleIsins,
				"max":          freshCandleIsins,
			}
			for _, tf := range []string{"three_months", "one_year", "max"} {
				if remoteNeeded, ok := fetchNeededCandles(cfg, freshCandleIsins, tf, false); ok {
					subTf[tf] = remoteNeeded
				}
			}
			if cRaw, cErr := subClient.CandlesForTimeframes(subTf); cErr == nil {
				subCandles = cRaw
			}
		}

		subBody := payload{
			SyncedAt:            time.Now().UTC(),
			PortfolioKey:        sc.HashPortfolioID(epID),
			PortfolioLabel:      epLabel,
			PortfolioKind:       epKind,
			Overview:            subOverview,
			Cash:                subCash,
			Holdings:            subHoldings,
			Transactions:        subTxs,
			Chart:               subChart,
			Candles:             subCandles,
			SavingsPlans:        subPlans,
			Watchlist:           subWatchlist,
			Quotes:              subQuotes,
			PerformanceMatrices: subPerf,
		}
		if err := upload(cfg, subBody); err != nil {
			rep.Fail(fmt.Sprintf("Extra portfolio %q upload failed: %v", epLabel, err))
			continue
		}
		subHoldingsCount := countArray(subHoldings, "holdings", "data")
		subTxCount := countArray(subTxs, "transactions", "data")
		result.Holdings += subHoldingsCount
		result.Transactions += subTxCount
		rep.Done(fmt.Sprintf("Extra portfolio %q synced (%d holdings, %d transactions)", epLabel, subHoldingsCount, subTxCount))
	}
	return result, nil
}

func mergeUniqueISINs(groups ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, group := range groups {
		for _, isin := range group {
			if isin == "" || seen[isin] {
				continue
			}
			seen[isin] = true
			out = append(out, isin)
		}
	}
	return out
}

func fetchNeededCandles(cfg config.Config, isins []string, timeframe string, includeBenchmarks bool) ([]string, bool) {
	baseURL, err := httpclient.ValidateServerURL(cfg.ServerURL)
	if err != nil {
		return nil, false
	}
	reqBody, err := json.Marshal(map[string]any{
		"isins":              isins,
		"timeframe":          timeframe,
		"include_benchmarks": includeBenchmarks,
	})
	if err != nil {
		return nil, false
	}
	req, err := http.NewRequest(
		http.MethodPost,
		baseURL+"/v1/market/candles/needed",
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.APIToken)

	httpClient := httpclient.New(15 * time.Second)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, false
	}
	var out struct {
		Needed []string `json:"needed"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, false
	}
	return out.Needed, true
}

func upload(cfg config.Config, body payload) error {
	baseURL, err := httpclient.ValidateServerURL(cfg.ServerURL)
	if err != nil {
		return err
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, baseURL+"/v1/sync", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.APIToken)

	resp, err := httpclient.New(60 * time.Second).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("%w (%s) — run `emmlin login` to link this device again", ErrServerTokenInvalid, resp.Status)
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("server returned %s", resp.Status)
	}
	return nil
}

// IsValidISIN checks standard 12-character alphanumeric ISIN syntax (e.g. US31188V1008).
func IsValidISIN(raw string) (string, bool) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if len(s) != 12 {
		return "", false
	}
	for i := 0; i < 12; i++ {
		c := s[i]
		isUpper := c >= 'A' && c <= 'Z'
		isDigit := c >= '0' && c <= '9'
		if i < 2 && !isUpper {
			return "", false
		}
		if !isUpper && !isDigit {
			return "", false
		}
	}
	return s, true
}

// FetchCandlesForISIN fetches read-only broker candlesticks (three_months, one_year, max)
// for a single ISIN (e.g. a previously sold stock) and uploads them to POST /v1/sync/candles.
func FetchCandlesForISIN(cfg config.Config, client *sc.Client, rawISIN string) (int, error) {
	isin, ok := IsValidISIN(rawISIN)
	if !ok {
		return 0, fmt.Errorf("invalid ISIN %q (expected 12-character ISIN like US31188V1008)", rawISIN)
	}
	byTimeframe := map[string][]string{
		"three_months": {isin},
		"one_year":     {isin},
		"max":          {isin},
	}
	candles, err := client.CandlesForTimeframes(byTimeframe)
	if err != nil {
		return 0, err
	}
	if len(candles) == 0 {
		return 0, fmt.Errorf("no candlesticks returned by Scalable for %s", isin)
	}
	if cfg.ServerURL == "" || cfg.APIToken == "" {
		return 0, fmt.Errorf("server_url and api_token are required in config (run `emmlin login` first)")
	}
	baseURL, err := httpclient.ValidateServerURL(cfg.ServerURL)
	if err != nil {
		return 0, err
	}
	perfMatrix, _ := client.PerformanceMatrix(isin)
	body, err := json.Marshal(struct {
		Candlesticks      json.RawMessage `json:"candlesticks"`
		PerformanceMatrix json.RawMessage `json:"performance_matrix,omitempty"`
	}{
		Candlesticks:      candles,
		PerformanceMatrix: perfMatrix,
	})
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequest(http.MethodPost, baseURL+"/v1/sync/candles", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.APIToken)

	resp, err := httpclient.New(30 * time.Second).Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return 0, fmt.Errorf("server returned %s", resp.Status)
	}
	var out struct {
		Stored int `json:"stored"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out.Stored, nil
}

// DescribeSyncError maps a failed sync into a stable code plus the message the UI can show.
// Codes are part of the POST /v1/sync/result contract.
func DescribeSyncError(err error) (code, message string) {
	if err == nil {
		return "ok", ""
	}
	message = trimSyncMessage(err.Error())
	switch {
	case errors.Is(err, sc.ErrNotLoggedIn):
		return "sc_not_logged_in", message
	case errors.Is(err, sc.ErrMacLocked):
		return "sc_mac_locked", message
	case errors.Is(err, sc.ErrRefreshRetryable):
		return "sc_session_unavailable", message
	case errors.Is(err, sc.ErrBackendGraphQL):
		return "sc_backend_error", message
	case errors.Is(err, sc.ErrBinaryNotFound):
		return "sc_binary_missing", message
	case errors.Is(err, ErrServerTokenInvalid):
		return "emmlin_token_invalid", message
	default:
		return "sync_failed", message
	}
}

func trimSyncMessage(msg string) string {
	msg = strings.TrimSpace(msg)
	if len(msg) > 500 {
		return msg[:500]
	}
	return msg
}

// ReportSyncResult tells the Emmlin server whether the local Scalable session can sync.
// A failure here must not hide the original sync error; callers log and continue.
func ReportSyncResult(cfg config.Config, ok bool, code, message string) error {
	if strings.TrimSpace(cfg.ServerURL) == "" || strings.TrimSpace(cfg.APIToken) == "" {
		return nil
	}
	baseURL, err := httpclient.ValidateServerURL(cfg.ServerURL)
	if err != nil {
		return err
	}
	payload := struct {
		OK      bool   `json:"ok"`
		Code    string `json:"code"`
		Message string `json:"message,omitempty"`
	}{
		OK:      ok,
		Code:    code,
		Message: trimSyncMessage(message),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, baseURL+"/v1/sync/result", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.APIToken)

	resp, err := httpclient.New(10 * time.Second).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("server returned %s on /v1/sync/result", resp.Status)
	}
	return nil
}

func countArray(raw json.RawMessage, _ ...string) int {
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return 0
	}
	return countLists(root, 0)
}

func countLists(node any, depth int) int {
	if depth > 6 {
		return 0
	}
	obj, ok := node.(map[string]any)
	if !ok {
		return 0
	}
	total := 0
	found := false
	for _, key := range []string{"items", "holdings", "transactions", "crypto_items"} {
		if arr, ok := obj[key].([]any); ok {
			total += len(arr)
			found = true
		}
	}
	if crypto, ok := obj["crypto"].(map[string]any); ok {
		if arr, ok := crypto["items"].([]any); ok {
			total += len(arr)
			found = true
		}
	}
	if found {
		return total
	}
	for _, key := range []string{"data", "result"} {
		if child, ok := obj[key]; ok {
			if n := countLists(child, depth+1); n > 0 || hasListKey(child) {
				return n
			}
		}
	}
	return 0
}

func hasListKey(node any) bool {
	obj, ok := node.(map[string]any)
	if !ok {
		return false
	}
	for _, key := range []string{"items", "holdings", "transactions", "crypto_items"} {
		if _, ok := obj[key].([]any); ok {
			return true
		}
	}
	return false
}
