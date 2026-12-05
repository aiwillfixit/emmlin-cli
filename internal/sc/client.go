package sc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Client wraps the official Scalable CLI binary (sc).
type Client struct {
	Path         string
	OnProgress   func(msg string)
	progressMu   sync.Mutex
	resolveMu    sync.Mutex
	resolvedPath string
}

func New(path string) *Client {
	if path == "" {
		path = "sc"
	}
	return &Client{Path: path}
}

// BinaryPath resolves and returns the absolute executable path for the `sc` CLI.
func (c *Client) BinaryPath() (string, error) {
	c.resolveMu.Lock()
	defer c.resolveMu.Unlock()
	if c.resolvedPath != "" {
		return c.resolvedPath, nil
	}
	resolved, err := ResolveBinary(c.Path)
	if err != nil {
		return "", err
	}
	c.resolvedPath = resolved
	return resolved, nil
}

func (c *Client) reportProgress(format string, args ...any) {
	if c == nil || c.OnProgress == nil {
		return
	}
	msg := fmt.Sprintf(format, args...)
	c.progressMu.Lock()
	c.OnProgress(msg)
	c.progressMu.Unlock()
}

func (c *Client) runJSON(args ...string) (json.RawMessage, error) {
	return c.runJSONContext(context.Background(), args...)
}

func (c *Client) runJSONContext(ctx context.Context, args ...string) (json.RawMessage, error) {
	binPath, err := c.BinaryPath()
	if err != nil {
		return nil, err
	}
	cmdArgs := append(args, "--json")
	cmd := exec.CommandContext(ctx, binPath, cmdArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = errorMessage(stdout.Bytes())
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, classifySCError(args, msg, err)
	}
	return json.RawMessage(stdout.Bytes()), nil
}

func errorMessage(stdout []byte) string {
	var env struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(stdout, &env) == nil && env.Error.Message != "" {
		return env.Error.Message
	}
	return strings.TrimSpace(string(stdout))
}

// Identity is the sc 1.3 session view Emmlin is allowed to print (never stores or prints real names).
type Identity struct {
	Label         string
	PersonID      string
	LocalReadOnly *bool
}

// BrokerIdentity carries only locally hashed broker account identifiers (never raw IDs or real names).
type BrokerIdentity struct {
	Provider        string `json:"provider"`
	PersonIDHash    string `json:"person_id_hash,omitempty"`
	PortfolioIDHash string `json:"portfolio_id_hash,omitempty"`
}

func hashIdentifier(namespace, value string) string {
	clean := strings.TrimSpace(value)
	if clean == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("scalytics:scalable:" + namespace + ":" + clean))
	return hex.EncodeToString(sum[:])
}

func (c *Client) WhoAmI() (string, error) {
	id, err := c.Identity()
	if err != nil {
		return "", err
	}
	return id.Label, nil
}

func (c *Client) Identity() (Identity, error) {
	raw, err := c.runJSON("whoami")
	if err != nil {
		return Identity{}, err
	}
	return parseIdentity(raw)
}

func (c *Client) PortfolioID() (string, error) {
	raw, err := c.runJSON("broker", "portfolios")
	if err != nil {
		return "", err
	}
	return parsePortfolioID(raw), nil
}

// BrokerIdentity resolves and locally SHA-256 hashes Scalable person & portfolio IDs.
// Raw IDs and personalDetails (firstName/lastName) never leave the local machine.
func (c *Client) BrokerIdentity() *BrokerIdentity {
	id, _ := c.Identity()
	return c.BrokerIdentityFrom(id)
}

// BrokerIdentityFrom builds a hashed BrokerIdentity using an already-fetched Identity
// so callers do not invoke `sc whoami` twice in the same sync.
func (c *Client) BrokerIdentityFrom(id Identity) *BrokerIdentity {
	var personHash, portfolioHash string
	if id.PersonID != "" {
		personHash = hashIdentifier("person", id.PersonID)
	}
	if pid, err := c.PortfolioID(); err == nil && pid != "" {
		portfolioHash = hashIdentifier("portfolio", pid)
	}
	if personHash == "" && portfolioHash == "" {
		return nil
	}
	return &BrokerIdentity{
		Provider:        "scalable",
		PersonIDHash:    personHash,
		PortfolioIDHash: portfolioHash,
	}
}

func parseIdentity(raw json.RawMessage) (Identity, error) {
	var root struct {
		Data struct {
			Email  string `json:"email"`
			UserID string `json:"user_id"`
			Result struct {
				PersonOverview struct {
					ID string `json:"id"`
				} `json:"personOverview"`
			} `json:"result"`
			Session struct {
				LocalReadOnly *bool `json:"local_read_only"`
			} `json:"session"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return Identity{}, err
	}
	personID := strings.TrimSpace(root.Data.Result.PersonOverview.ID)
	if personID == "" {
		personID = strings.TrimSpace(root.Data.UserID)
	}
	id := Identity{
		Label:         "authenticated",
		PersonID:      personID,
		LocalReadOnly: root.Data.Session.LocalReadOnly,
	}
	if root.Data.Email != "" {
		id.Label = root.Data.Email
	} else if len(personID) >= 8 {
		id.Label = fmt.Sprintf("scalable:%s…%s", personID[:4], personID[len(personID)-4:])
	} else if personID != "" {
		id.Label = personID
	}
	return id, nil
}

func parsePortfolioID(raw json.RawMessage) string {
	var root struct {
		Data struct {
			Resolution struct {
				AutoResolvedPortfolioID string `json:"auto_resolved_portfolio_id"`
			} `json:"resolution"`
			Portfolios []struct {
				PortfolioID string `json:"portfolio_id"`
			} `json:"portfolios"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return ""
	}
	if id := strings.TrimSpace(root.Data.Resolution.AutoResolvedPortfolioID); id != "" {
		return id
	}
	if len(root.Data.Portfolios) > 0 {
		return strings.TrimSpace(root.Data.Portfolios[0].PortfolioID)
	}
	return ""
}

func (c *Client) Holdings() (json.RawMessage, error) {
	return c.runJSON("broker", "holdings")
}

func (c *Client) Overview() (json.RawMessage, error) {
	return c.runJSON("broker", "overview")
}

func (c *Client) CashBreakdown() (json.RawMessage, error) {
	return c.runJSON("broker", "cash-breakdown")
}

func (c *Client) PortfolioChart(timeframe string) (json.RawMessage, error) {
	if timeframe == "" {
		timeframe = "1y"
	}
	return c.runJSON("broker", "chart", "--timeframe", timeframe)
}

const candleCacheTTL = 6 * time.Hour

type candleCacheEntry struct {
	FetchedAt time.Time       `json:"fetched_at"`
	Data      json.RawMessage `json:"data"`
}

func candleCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "emmlin", "candles-cache.json")
}

func loadCandleCache() map[string]candleCacheEntry {
	cache := map[string]candleCacheEntry{}
	path := candleCachePath()
	if path == "" {
		return cache
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cache
	}
	_ = json.Unmarshal(data, &cache)
	if cache == nil {
		cache = map[string]candleCacheEntry{}
	}
	return cache
}

func saveCandleCache(cache map[string]candleCacheEntry) {
	path := candleCachePath()
	if path == "" {
		return
	}
	data, err := json.Marshal(cache)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o600)
}

const maxCandleCacheTTL = 24 * time.Hour

func candleCacheKey(isin, timeframe string) string {
	if timeframe == "" || timeframe == "one_year" {
		return isin
	}
	return isin + "|" + timeframe
}

func freshCandleEntryFor(cache map[string]candleCacheEntry, key string, ttl time.Duration, now time.Time) (json.RawMessage, bool) {
	entry, ok := cache[key]
	if !ok || len(entry.Data) == 0 {
		return nil, false
	}
	if now.Sub(entry.FetchedAt) > ttl {
		return nil, false
	}
	return entry.Data, true
}

func freshCandleEntry(cache map[string]candleCacheEntry, isin string, now time.Time) (json.RawMessage, bool) {
	return freshCandleEntryFor(cache, isin, candleCacheTTL, now)
}

// HoldingISINs returns up to 20 ISINs of the largest open positions.
func HoldingISINs(holdings json.RawMessage) []string {
	refs := holdingRefs(holdings)
	if len(refs) > 20 {
		refs = refs[:20]
	}
	isins := make([]string, 0, len(refs))
	for _, ref := range refs {
		isins = append(isins, ref.isin)
	}
	return isins
}

// WatchlistISINs returns up to 30 valid ISINs from a read-only broker watchlist payload.
func WatchlistISINs(watchlist json.RawMessage) []string {
	if len(watchlist) == 0 {
		return nil
	}
	var root any
	if json.Unmarshal(watchlist, &root) != nil {
		return nil
	}
	var isins []string
	seen := map[string]bool{}
	var walk func(any)
	walk = func(node any) {
		switch n := node.(type) {
		case []any:
			for _, item := range n {
				walk(item)
			}
		case map[string]any:
			if isin := strings.ToUpper(strings.TrimSpace(isinOf(n))); validISIN(isin) && !seen[isin] {
				seen[isin] = true
				isins = append(isins, isin)
			}
			for _, key := range []string{"items", "watchlist", "entries", "securities", "data", "result"} {
				if child, ok := n[key]; ok {
					walk(child)
				}
			}
		}
	}
	walk(root)
	if len(isins) > 30 {
		isins = isins[:30]
	}
	return isins
}

// HoldingCandles loads one year of OHLC bars for the largest open positions.
// Cached per ISIN for 6h to avoid hammering broker rate limits; failures are skipped.
func (c *Client) HoldingCandles(holdings json.RawMessage) (json.RawMessage, error) {
	return c.CandlesForISINs(HoldingISINs(holdings))
}

// CandlesForISINs loads one year of OHLC bars only for the requested ISINs.
func (c *Client) CandlesForISINs(isins []string) (json.RawMessage, error) {
	return c.CandlesForTimeframes(map[string][]string{"one_year": isins})
}

// CandlesForTimeframes loads OHLC bars across multiple timeframes (e.g. three_months, one_year, max)
// with per-(isin, timeframe) local caching and gentle pacing to respect broker rate limits.
func (c *Client) CandlesForTimeframes(byTimeframe map[string][]string) (json.RawMessage, error) {
	type job struct {
		timeframe string
		isin      string
		ttl       time.Duration
	}
	var jobs []job
	for _, tf := range []string{"three_months", "one_year", "max"} {
		isins := byTimeframe[tf]
		if len(isins) == 0 {
			continue
		}
		ttl := candleCacheTTL
		if tf == "max" {
			ttl = maxCandleCacheTTL
		}
		for _, isin := range isins {
			jobs = append(jobs, job{timeframe: tf, isin: isin, ttl: ttl})
		}
	}
	if len(jobs) == 0 {
		return nil, nil
	}

	const maxCandleFetchesPerSync = 12

	now := time.Now().UTC()
	cache := loadCandleCache()
	results := make([]json.RawMessage, len(jobs))
	dirty := false

	plannedFetches := 0
	for _, j := range jobs {
		key := candleCacheKey(j.isin, j.timeframe)
		if _, ok := freshCandleEntryFor(cache, key, j.ttl, now); !ok {
			plannedFetches++
			if plannedFetches >= maxCandleFetchesPerSync {
				break
			}
		}
	}

	liveFetches := 0
	for i, j := range jobs {
		key := candleCacheKey(j.isin, j.timeframe)
		if cached, ok := freshCandleEntryFor(cache, key, j.ttl, now); ok {
			results[i] = cached
			continue
		}
		if liveFetches >= maxCandleFetchesPerSync {
			continue
		}
		liveFetches++
		if plannedFetches > 0 {
			pct := (liveFetches * 100) / plannedFetches
			c.reportProgress("Fetching candlesticks (%d/%d · %d%% · %s)…", liveFetches, plannedFetches, pct, j.isin)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		raw, err := c.runJSONContext(ctx, "broker", "candlesticks", "--isin", j.isin, "--timeframe", j.timeframe)
		cancel()
		if err != nil {
			// Immediately stop remaining candle fetches if Scalable rate-limits us
			if strings.Contains(strings.ToUpper(err.Error()), "RATE_LIMITED") {
				c.reportProgress("Broker rate limit reached — pausing remaining candlestick refreshes")
				break
			}
			time.Sleep(250 * time.Millisecond)
			continue
		}
		// Tag each series payload with its requested timeframe so the server normalizer preserves it reliably
		wrapped, wErr := json.Marshal(map[string]any{
			"isin":      j.isin,
			"timeframe": j.timeframe,
			"raw":       raw,
		})
		if wErr != nil {
			continue
		}
		results[i] = wrapped
		cache[key] = candleCacheEntry{FetchedAt: now, Data: wrapped}
		dirty = true
		time.Sleep(250 * time.Millisecond)
	}
	if dirty {
		saveCandleCache(cache)
	}

	kept := make([]json.RawMessage, 0, len(results))
	for _, item := range results {
		if len(item) > 0 {
			kept = append(kept, item)
		}
	}
	if len(kept) == 0 {
		return nil, nil
	}
	return json.Marshal(map[string]any{
		"items": kept,
	})
}

type holdingRef struct {
	isin  string
	value float64
}

func holdingRefs(raw json.RawMessage) []holdingRef {
	var root any
	if json.Unmarshal(raw, &root) != nil {
		return nil
	}
	var refs []holdingRef
	seen := map[string]bool{}
	var walk func(any)
	walk = func(node any) {
		switch n := node.(type) {
		case []any:
			for _, item := range n {
				walk(item)
			}
		case map[string]any:
			if isin := isinOf(n); validISIN(isin) && !seen[isin] && positionOpen(n) {
				seen[isin] = true
				refs = append(refs, holdingRef{isin: isin, value: holdingValue(n)})
			}
			for _, key := range []string{"items", "holdings", "positions", "crypto_items", "cryptoItems", "data", "result", "crypto"} {
				if child, ok := n[key]; ok {
					walk(child)
				}
			}
		}
	}
	walk(root)
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].value > refs[j].value })
	return refs
}

func isinOf(n map[string]any) string {
	if s, ok := n["isin"].(string); ok && s != "" {
		return s
	}
	for _, key := range []string{"instrument", "security"} {
		child, ok := n[key].(map[string]any)
		if !ok {
			continue
		}
		if s, ok := child["isin"].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func validISIN(s string) bool {
	if len(s) != 12 {
		return false
	}
	for i, r := range s {
		switch {
		case i < 2 && r >= 'A' && r <= 'Z':
		case i >= 2 && i < 11 && ((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')):
		case i == 11 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

func positionOpen(n map[string]any) bool {
	saw := false
	for _, key := range []string{"quantity", "shares", "units", "numberOfShares"} {
		v, ok := n[key]
		if !ok {
			continue
		}
		f, ok := asFloat(v)
		if !ok {
			continue
		}
		saw = true
		if f != 0 {
			return true
		}
	}
	return !saw
}

func holdingValue(n map[string]any) float64 {
	for _, key := range []string{"valuation", "marketValue", "currentValue", "positionValue"} {
		if f, ok := asFloat(n[key]); ok {
			return f
		}
	}
	return 0
}

func (c *Client) Transactions() (json.RawMessage, error) {
	items, cryptoItems, err := c.allTransactions()
	if err != nil {
		return nil, err
	}
	c.attachOrderFees(items)
	payload := map[string]any{
		"ok": true,
		"data": map[string]any{
			"result": map[string]any{
				"items": items,
				"crypto": map[string]any{
					"items": cryptoItems,
				},
			},
		},
	}
	return json.Marshal(payload)
}

func (c *Client) Overnight() (json.RawMessage, error) {
	raw, err := c.runJSON("overnight")
	if err != nil {
		return nil, err
	}
	txs := c.overnightTransactions()
	if len(txs) == 0 {
		return raw, nil
	}
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return raw, nil
	}
	if data, ok := root["data"].(map[string]any); ok {
		if res, ok := data["result"].(map[string]any); ok {
			res["transactions"] = txs
			if merged, mErr := json.Marshal(root); mErr == nil {
				return merged, nil
			}
		}
	}
	return raw, nil
}

func (c *Client) overnightTransactions() []map[string]any {
	var items []map[string]any
	cursor := ""
	seen := map[string]bool{}
	for page := 0; page < 10; page++ {
		args := []string{"overnight", "transactions", "--page-size", "100"}
		if cursor != "" {
			args = append(args, "--cursor", cursor)
		}
		raw, err := c.runJSON(args...)
		if err != nil {
			break
		}
		var env struct {
			Data struct {
				Result struct {
					Items  []map[string]any `json:"items"`
					Cursor string           `json:"cursor"`
				} `json:"result"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &env) != nil {
			break
		}
		items = append(items, env.Data.Result.Items...)
		next := env.Data.Result.Cursor
		if next == "" || seen[next] {
			break
		}
		seen[next] = true
		cursor = next
	}
	return items
}

func (c *Client) SavingsPlans() (json.RawMessage, error) {
	return c.runJSON("broker", "savings-plans")
}

// Watchlist reads the broker watchlist strictly read-only (never calls add/remove).
func (c *Client) Watchlist() (json.RawMessage, error) {
	return c.runJSON("broker", "watchlist", "--include-year-to-date")
}

func (c *Client) allTransactions() ([]map[string]any, []map[string]any, error) {
	var items []map[string]any
	var cryptoItems []map[string]any
	cursor := ""
	cryptoCursor := ""
	seen := map[string]bool{}
	for page := 0; page < 40; page++ {
		args := []string{"broker", "transactions", "--page-size", "100"}
		if cursor != "" {
			args = append(args, "--cursor", cursor)
		}
		if cryptoCursor != "" {
			args = append(args, "--crypto-cursor", cryptoCursor)
		}
		raw, err := c.runJSON(args...)
		if err != nil {
			return nil, nil, err
		}
		var env struct {
			Data struct {
				Result struct {
					Items  []map[string]any `json:"items"`
					Cursor string           `json:"cursor"`
					Crypto struct {
						Items  []map[string]any `json:"items"`
						Cursor string           `json:"cursor"`
					} `json:"crypto"`
				} `json:"result"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, nil, err
		}
		items = append(items, env.Data.Result.Items...)
		cryptoItems = append(cryptoItems, env.Data.Result.Crypto.Items...)
		c.reportProgress("Fetching transactions (page %d · %d items)…", page+1, len(items)+len(cryptoItems))
		next := env.Data.Result.Cursor
		nextCrypto := env.Data.Result.Crypto.Cursor
		if next == "" && nextCrypto == "" {
			break
		}
		if next == cursor && nextCrypto == cryptoCursor {
			break
		}
		if next != "" && seen[next] {
			break
		}
		if len(env.Data.Result.Items) == 0 && len(env.Data.Result.Crypto.Items) == 0 {
			break
		}
		if next != "" {
			seen[next] = true
		}
		cursor = next
		cryptoCursor = nextCrypto
	}
	return items, cryptoItems, nil
}

func (c *Client) attachOrderFees(items []map[string]any) {
	var work []map[string]any
	for _, item := range items {
		if feeEligible(item) {
			work = append(work, item)
		}
	}
	if len(work) == 0 {
		return
	}
	cache := loadFeeCache()
	var missing []map[string]any
	for _, item := range work {
		id, _ := item["id"].(string)
		hit, ok := cache[id]
		if !ok {
			missing = append(missing, item)
			continue
		}
		if hit.Fee != nil {
			item["fees"] = *hit.Fee
		}
		if hit.Tax != nil {
			item["tax_amount"] = *hit.Tax
		}
	}
	// A cold cache must not fire hundreds of detail calls in one sync.
	if len(missing) > 40 {
		missing = missing[:40]
	}
	if len(missing) == 0 {
		return
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	totalMissing := len(missing)
	completed := 0
	for _, item := range missing {
		wg.Add(1)
		go func(item map[string]any) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			id, _ := item["id"].(string)
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			raw, err := c.runJSONContext(ctx, "broker", "transaction", "details", "--transaction-id", id)
			mu.Lock()
			completed++
			done := completed
			mu.Unlock()
			c.reportProgress("Fetching order fees (%d/%d · %d%%)…", done, totalMissing, (done*100)/totalMissing)
			if err != nil {
				return
			}
			fee, tax, okFee, okTax := feeAndTax(raw)
			hit := feeHit{}
			if okFee {
				item["fees"] = fee
				hit.Fee = &fee
			}
			if okTax {
				item["tax_amount"] = tax
				hit.Tax = &tax
			}
			mu.Lock()
			cache[id] = hit
			mu.Unlock()
		}(item)
	}
	wg.Wait()
	saveFeeCache(cache)
}

type feeHit struct {
	Fee *float64 `json:"fee"`
	Tax *float64 `json:"tax"`
}

func feeCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "emmlin", "fee-cache.json")
}

func loadFeeCache() map[string]feeHit {
	cache := map[string]feeHit{}
	path := feeCachePath()
	if path == "" {
		return cache
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cache
	}
	_ = json.Unmarshal(data, &cache)
	if cache == nil {
		cache = map[string]feeHit{}
	}
	return cache
}

func saveFeeCache(cache map[string]feeHit) {
	path := feeCachePath()
	if path == "" {
		return
	}
	data, err := json.Marshal(cache)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o600)
}

func feeEligible(item map[string]any) bool {
	kind, _ := item["security_transaction_type"].(string)
	id, _ := item["id"].(string)
	if id == "" {
		return false
	}
	switch strings.ToUpper(kind) {
	case "SINGLE", "BUY", "SELL", "SAVINGS_PLAN":
		return true
	default:
		return false
	}
}

func feeAndTax(raw json.RawMessage) (fee float64, tax float64, okFee bool, okTax bool) {
	var env map[string]any
	if json.Unmarshal(raw, &env) != nil {
		return 0, 0, false, false
	}
	result := dig(env, "data", "result")
	trade := dig(result, "security_trade")
	amounts := dig(trade, "trade_transaction_amounts")
	for _, key := range []string{"transaction_fee", "venue_fee", "crypto_spread_fee"} {
		if n, ok := asFloat(amounts[key]); ok {
			fee += n
			okFee = true
		}
	}
	if n, ok := asFloat(trade["fee"]); ok {
		fee += n
		okFee = true
	}
	if n, ok := asFloat(amounts["tax_amount"]); ok {
		tax += n
		okTax = true
	}
	if n, ok := asFloat(trade["taxes"]); ok {
		tax += n
		okTax = true
	}
	if n, ok := asFloat(trade["aggregated_transaction_taxes"]); ok {
		tax += n
		okTax = true
	}
	return fee, tax, okFee, okTax
}

func dig(node any, keys ...string) map[string]any {
	cur := node
	for _, key := range keys {
		obj, ok := cur.(map[string]any)
		if !ok {
			return map[string]any{}
		}
		cur = obj[key]
	}
	obj, ok := cur.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return obj
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
