package syncer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/httpclient"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
)

type Result struct {
	Holdings     int
	Transactions int
	Uploaded     bool
}

type payload struct {
	SyncedAt       time.Time          `json:"synced_at"`
	BrokerIdentity *sc.BrokerIdentity `json:"broker_identity,omitempty"`
	Overview       json.RawMessage    `json:"overview,omitempty"`
	Cash           json.RawMessage    `json:"cash_breakdown,omitempty"`
	Holdings       json.RawMessage    `json:"holdings,omitempty"`
	Transactions   json.RawMessage    `json:"transactions,omitempty"`
	Chart          json.RawMessage    `json:"chart,omitempty"`
	Candles        json.RawMessage    `json:"candlesticks,omitempty"`
	Overnight      json.RawMessage    `json:"overnight,omitempty"`
	SavingsPlans   json.RawMessage    `json:"savings_plans,omitempty"`
	Watchlist      json.RawMessage    `json:"watchlist,omitempty"`
}

func Run(cfg config.Config, client *sc.Client) (Result, error) {
	var result Result

	brokerID := client.BrokerIdentity()

	overview, err := client.Overview()
	if err != nil {
		return result, err
	}
	cash, err := client.CashBreakdown()
	if err != nil {
		return result, err
	}
	holdings, err := client.Holdings()
	if err != nil {
		return result, err
	}
	// These three are small. Fetch them before the order-detail burst, which can hit the broker rate limit.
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
	// Fetch transactions before optional candlestick refreshes so a broker rate limit on candles
	// can never abort the core portfolio sync.
	txs, err := client.Transactions()
	if err != nil {
		return result, err
	}
	holdingIsins := sc.HoldingISINs(holdings)
	watchlistIsins := sc.WatchlistISINs(watchlist)
	isins := mergeUniqueISINs(holdingIsins, watchlistIsins)
	byTimeframe := map[string][]string{
		"three_months": isins,
		"one_year":     isins,
		"max":          isins,
	}
	if cfg.ServerURL != "" && cfg.APIToken != "" && len(isins) > 0 {
		for _, tf := range []string{"three_months", "one_year", "max"} {
			includeBench := tf == "one_year" || tf == "max"
			if remoteNeeded, ok := fetchNeededCandles(cfg, isins, tf, includeBench); ok {
				byTimeframe[tf] = remoteNeeded
			}
		}
	}
	candles, candlesErr := client.CandlesForTimeframes(byTimeframe)
	if candlesErr != nil {
		candles = nil
	}

	result.Holdings = countArray(holdings, "holdings", "data")
	result.Transactions = countArray(txs, "transactions", "data")

	body := payload{
		SyncedAt:       time.Now().UTC(),
		BrokerIdentity: brokerID,
		Overview:       overview,
		Cash:           cash,
		Holdings:       holdings,
		Transactions:   txs,
		Chart:          chart,
		Candles:        candles,
		Overnight:      overnight,
		SavingsPlans:   plans,
		Watchlist:      watchlist,
	}

	if cfg.ServerURL == "" || cfg.APIToken == "" {
		// Local dry-run: sc worked, nothing uploaded yet.
		return result, nil
	}

	if err := upload(cfg, body); err != nil {
		return result, err
	}
	result.Uploaded = true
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
	if resp.StatusCode >= 300 {
		return fmt.Errorf("server returned %s", resp.Status)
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
