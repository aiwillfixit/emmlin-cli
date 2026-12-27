package sc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Client wraps the official Scalable CLI binary (sc).
type Client struct {
	Path                string
	PortfolioIDOverride string
	OnProgress          func(msg string)
	progressMu          sync.Mutex
	resolveMu           sync.Mutex
	resolvedPath        string
	capMu               sync.Mutex
	capsLoaded          bool
	caps                Capabilities
}

// WithPortfolioID returns a Client targeting a specific broker portfolio (e.g. a Junior depot)
// via `--portfolio-id`, reusing the resolved binary path and cached capabilities.
func (c *Client) WithPortfolioID(id string) *Client {
	c.resolveMu.Lock()
	resolved := c.resolvedPath
	c.resolveMu.Unlock()
	c.capMu.Lock()
	capsLoaded := c.capsLoaded
	caps := c.caps
	c.capMu.Unlock()
	return &Client{
		Path:                c.Path,
		PortfolioIDOverride: strings.TrimSpace(id),
		OnProgress:          c.OnProgress,
		resolvedPath:        resolved,
		capsLoaded:          capsLoaded,
		caps:                caps,
	}
}

func (c *Client) brokerArgs(sub ...string) []string {
	args := make([]string, 0, len(sub)+3)
	args = append(args, "broker")
	args = append(args, sub...)
	if id := strings.TrimSpace(c.PortfolioIDOverride); id != "" {
		args = append(args, "--portfolio-id", id)
	}
	return args
}

// HashPortfolioID locally SHA-256 hashes a raw broker portfolio ID so it never leaves the device.
func HashPortfolioID(rawID string) string {
	return hashIdentifier("portfolio", rawID)
}

// Capabilities describes the locally reported version and commands of the `sc` CLI.
type Capabilities struct {
	Version  string
	Commands map[string]bool
}

// Has reports whether the installed `sc` binary advertises the given command.
func (caps Capabilities) Has(command string) bool {
	if len(caps.Commands) == 0 {
		return false
	}
	return caps.Commands[strings.TrimSpace(command)]
}

var semverPattern = regexp.MustCompile(`v?\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?`)

func parseVersionString(raw string) string {
	match := semverPattern.FindString(strings.TrimSpace(raw))
	return strings.TrimPrefix(match, "v")
}

func parseCapabilities(raw []byte) (Capabilities, error) {
	data := unwrapDataEnvelope(json.RawMessage(raw))
	var payload struct {
		Version  string   `json:"version"`
		Commands []string `json:"commands"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return Capabilities{}, err
	}
	cmds := make(map[string]bool, len(payload.Commands))
	for _, cmd := range payload.Commands {
		trimmed := strings.TrimSpace(cmd)
		if trimmed != "" {
			cmds[trimmed] = true
		}
	}
	return Capabilities{
		Version:  strings.TrimSpace(payload.Version),
		Commands: cmds,
	}, nil
}

// Capabilities inspects the installed `sc` binary locally (0 Scalable API calls)
// and caches the result on the Client. Falls back to `sc --version` if `capabilities`
// is unavailable on older binaries.
func (c *Client) Capabilities() (Capabilities, error) {
	c.capMu.Lock()
	if c.capsLoaded {
		caps := c.caps
		c.capMu.Unlock()
		return caps, nil
	}
	c.capMu.Unlock()

	binPath, err := c.BinaryPath()
	if err != nil {
		return Capabilities{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var caps Capabilities
	var capErr error

	cmd := exec.CommandContext(ctx, binPath, "capabilities")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if runErr := cmd.Run(); runErr == nil {
		caps, capErr = parseCapabilities(stdout.Bytes())
	} else {
		capErr = runErr
	}

	if capErr != nil || caps.Version == "" {
		vCtx, vCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer vCancel()
		vCmd := exec.CommandContext(vCtx, binPath, "--version")
		var vOut, vErr bytes.Buffer
		vCmd.Stdout = &vOut
		vCmd.Stderr = &vErr
		if runErr := vCmd.Run(); runErr == nil {
			if v := parseVersionString(vOut.String() + "\n" + vErr.String()); v != "" {
				caps.Version = v
				capErr = nil
			}
		}
	}

	if capErr != nil {
		return Capabilities{}, capErr
	}

	c.capMu.Lock()
	c.caps = caps
	c.capsLoaded = true
	c.capMu.Unlock()
	return caps, nil
}

func New(path string) *Client {
	if path == "" {
		if runtime.GOOS == "windows" {
			path = "scalable-cli.exe"
		} else {
			path = "sc"
		}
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
	cmdArgs := append(append([]string(nil), args...), "--json")
	for attempt := 0; attempt < 2; attempt++ {
		cmd := exec.CommandContext(ctx, binPath, cmdArgs...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			errCode, jsonMsg := errorDetails(stdout.Bytes())
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = jsonMsg
			}
			if msg == "" {
				msg = err.Error()
			}
			classified := classifySCErrorWithCode(args, errCode, msg, err)
			if attempt == 0 && errors.Is(classified, ErrRefreshRetryable) {
				timer := time.NewTimer(2 * time.Second)
				select {
				case <-timer.C:
					continue
				case <-ctx.Done():
					timer.Stop()
					return nil, classified
				}
			}
			return nil, classified
		}
		return json.RawMessage(stdout.Bytes()), nil
	}
	return nil, fmt.Errorf("sc %s failed after retry", strings.Join(args, " "))
}

func errorDetails(stdout []byte) (code, msg string) {
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(stdout, &env) == nil {
		if env.Error.Code != "" || env.Error.Message != "" {
			return strings.TrimSpace(env.Error.Code), strings.TrimSpace(env.Error.Message)
		}
	}
	return "", strings.TrimSpace(string(stdout))
}

func errorMessage(stdout []byte) string {
	_, msg := errorDetails(stdout)
	return msg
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

func versionAtLeast(raw string, wantMajor, wantMinor int) bool {
	clean := parseVersionString(raw)
	if clean == "" {
		return false
	}
	if idx := strings.IndexAny(clean, "-+"); idx >= 0 {
		clean = clean[:idx]
	}
	parts := strings.Split(clean, ".")
	if len(parts) < 2 {
		return false
	}
	var major, minor int
	if _, err := fmt.Sscanf(parts[0], "%d", &major); err != nil {
		return false
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &minor); err != nil {
		return false
	}
	if major != wantMajor {
		return major > wantMajor
	}
	return minor >= wantMinor
}

func isUnrecognizedSCFlag(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "unexpected argument") ||
		strings.Contains(lower, "unknown flag") ||
		strings.Contains(lower, "unrecognized option") ||
		strings.Contains(lower, "found argument")
}

func (c *Client) Holdings() (json.RawMessage, error) {
	if caps, err := c.Capabilities(); err == nil && versionAtLeast(caps.Version, 1, 5) {
		raw, ytdErr := c.runJSON(c.brokerArgs("holdings", "--include-year-to-date")...)
		if ytdErr == nil {
			return raw, nil
		}
		if !isUnrecognizedSCFlag(ytdErr) {
			return nil, ytdErr
		}
	}
	return c.runJSON(c.brokerArgs("holdings")...)
}

func (c *Client) Overview() (json.RawMessage, error) {
	return c.runJSON(c.brokerArgs("overview")...)
}

func (c *Client) CashBreakdown() (json.RawMessage, error) {
	return c.runJSON(c.brokerArgs("cash-breakdown")...)
}

func (c *Client) PortfolioChart(timeframe string) (json.RawMessage, error) {
	if timeframe == "" {
		timeframe = "1y"
	}
	return c.runJSON(c.brokerArgs("chart", "--timeframe", timeframe)...)
}

const (
	quotesBatchSize        = 100
	maxWealthPortfolios    = 10
	maxRetirementAccounts  = 10
	perfMatrixCacheTTL     = 24 * time.Hour
	maxPerfMatrixFetchSync = 25
)

func isValidISINCode(raw string) (string, bool) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if len(s) != 12 {
		return "", false
	}
	for i := 0; i < 12; i++ {
		ch := s[i]
		isLetter := ch >= 'A' && ch <= 'Z'
		isDigit := ch >= '0' && ch <= '9'
		if i < 2 && !isLetter {
			return "", false
		}
		if !isLetter && !isDigit {
			return "", false
		}
	}
	return s, true
}

func isUnrecognizedSCSubcommand(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "unrecognized subcommand") ||
		strings.Contains(lower, "unknown command") ||
		strings.Contains(lower, "invalid subcommand")
}

func isSCRateLimited(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "rate_limited") ||
		strings.Contains(lower, "rate limit") ||
		strings.Contains(lower, "too many requests") ||
		strings.Contains(lower, "429")
}

func unwrapDataEnvelope(raw json.RawMessage) json.RawMessage {
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &env) == nil && len(bytes.TrimSpace(env.Data)) > 0 {
		return env.Data
	}
	return raw
}

func extractQuoteItems(raw json.RawMessage) []json.RawMessage {
	data := unwrapDataEnvelope(raw)
	var root struct {
		Items []json.RawMessage `json:"items"`
	}
	if json.Unmarshal(data, &root) != nil {
		return nil
	}
	return root.Items
}

// Quotes fetches consolidated batch quote snapshots (mid/bid/ask/spread) via sc v1.4+
// for up to 100 distinct ISINs per command without requiring a Broker portfolio selection.
func (c *Client) Quotes(isins []string) (json.RawMessage, error) {
	if caps, err := c.Capabilities(); err == nil && len(caps.Commands) > 0 && !caps.Has("quotes") {
		return nil, nil
	}
	seen := map[string]bool{}
	clean := make([]string, 0, len(isins))
	for _, raw := range isins {
		isin, ok := isValidISINCode(raw)
		if !ok || seen[isin] {
			continue
		}
		seen[isin] = true
		clean = append(clean, isin)
	}
	if len(clean) == 0 {
		return nil, nil
	}

	var merged []json.RawMessage
	for i := 0; i < len(clean); i += quotesBatchSize {
		end := i + quotesBatchSize
		if end > len(clean) {
			end = len(clean)
		}
		chunk := clean[i:end]
		raw, err := c.runJSON("quotes", "--isin", strings.Join(chunk, ","))
		if err != nil {
			if isUnrecognizedSCSubcommand(err) || len(merged) == 0 {
				return nil, err
			}
			break
		}
		merged = append(merged, extractQuoteItems(raw)...)
	}
	if len(merged) == 0 {
		return nil, nil
	}
	out, err := json.Marshal(map[string]any{"items": merged})
	if err != nil {
		return nil, err
	}
	return json.RawMessage(out), nil
}

type wealthPortfolioMeta struct {
	PortfolioID   string `json:"portfolio_id"`
	DisplayName   string `json:"display_name"`
	PortfolioType string `json:"portfolio_type"`
	Cancelled     *bool  `json:"cancelled"`
	Invested      *bool  `json:"invested"`
}

func projectWealthEntry(meta wealthPortfolioMeta, overviewRaw json.RawMessage) map[string]any {
	data := unwrapDataEnvelope(overviewRaw)
	var overviewMap map[string]any
	if err := json.Unmarshal(data, &overviewMap); err != nil {
		overviewMap = map[string]any{}
	}
	// Privacy invariant: raw Scalable Wealth portfolio IDs must never leave the local machine.
	delete(overviewMap, "portfolio_id")
	delete(overviewMap, "id")

	entry := map[string]any{
		"portfolio_id_hash": hashIdentifier("wealth_portfolio", meta.PortfolioID),
		"display_name":      strings.TrimSpace(meta.DisplayName),
		"portfolio_type":    strings.TrimSpace(meta.PortfolioType),
		"overview":          overviewMap,
	}
	if meta.Invested != nil {
		entry["invested"] = *meta.Invested
	}
	return entry
}

// Wealth fetches read-only Scalable Wealth portfolios & valuations (sc v1.4+).
// Raw Wealth portfolio IDs are hashed locally before returning.
func (c *Client) Wealth() (json.RawMessage, error) {
	if caps, err := c.Capabilities(); err == nil && len(caps.Commands) > 0 && (!caps.Has("wealth.portfolios") || !caps.Has("wealth.overview")) {
		return nil, nil
	}
	rawList, err := c.runJSON("wealth", "portfolios")
	if err != nil {
		return nil, err
	}
	data := unwrapDataEnvelope(rawList)
	var root struct {
		Portfolios []wealthPortfolioMeta `json:"portfolios"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}

	out := make([]map[string]any, 0, len(root.Portfolios))
	for _, p := range root.Portfolios {
		if len(out) >= maxWealthPortfolios {
			break
		}
		if strings.TrimSpace(p.PortfolioID) == "" {
			continue
		}
		if p.Cancelled != nil && *p.Cancelled {
			continue
		}
		rawOverview, ovErr := c.runJSON("wealth", "overview", "--portfolio-id", p.PortfolioID)
		if ovErr != nil {
			if errors.Is(ovErr, ErrNotLoggedIn) || errors.Is(ovErr, ErrMacLocked) || isSCRateLimited(ovErr) {
				break
			}
			continue
		}
		out = append(out, projectWealthEntry(p, rawOverview))
	}

	encoded, err := json.Marshal(map[string]any{"portfolios": out})
	if err != nil {
		return nil, err
	}
	return json.RawMessage(encoded), nil
}

func projectRetirementEntry(rawData json.RawMessage) map[string]any {
	var parsed map[string]any
	if err := json.Unmarshal(rawData, &parsed); err != nil {
		return map[string]any{}
	}
	var rawProductID string
	entry := map[string]any{}
	if status, ok := parsed["status"].(string); ok && strings.TrimSpace(status) != "" {
		entry["status"] = strings.TrimSpace(status)
	}
	if acc, ok := parsed["account"].(map[string]any); ok {
		if id, ok := acc["product_id"].(string); ok {
			rawProductID = id
		}
		for _, k := range []string{"display_name", "product_type", "account_opening_status", "state"} {
			if v, exists := acc[k]; exists && v != nil {
				entry[k] = v
			}
		}
		// Privacy invariant: raw Scalable Retirement product IDs must never leave the local machine.
		delete(acc, "product_id")
		delete(acc, "id")
	}
	if rawProductID == "" {
		if id, ok := parsed["product_id"].(string); ok {
			rawProductID = id
		}
	}
	if hash := hashIdentifier("retirement_product", rawProductID); hash != "" {
		entry["product_id_hash"] = hash
	}
	for _, k := range []string{
		"total_value_including_cash",
		"invested_value",
		"cash_balance",
		"cash_available_to_invest",
		"returns",
		"withdrawal_plan",
		"asset_allocation",
	} {
		if v, exists := parsed[k]; exists && v != nil {
			entry[k] = v
		}
	}
	return entry
}

// Retirement fetches read-only Scalable Retirement account overviews (sc v1.5+).
// Raw Retirement product IDs are hashed locally before returning.
func (c *Client) Retirement() (json.RawMessage, error) {
	if caps, err := c.Capabilities(); err == nil && len(caps.Commands) > 0 && !caps.Has("retirement.overview") {
		return nil, nil
	}
	raw, err := c.runJSON("retirement", "overview")
	if err != nil {
		return nil, err
	}
	data := unwrapDataEnvelope(raw)
	var meta struct {
		Status   string `json:"status"`
		Accounts []struct {
			ProductID string `json:"product_id"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, err
	}

	switch meta.Status {
	case "no_retirement_account":
		return json.RawMessage(`{"accounts":[]}`), nil
	case "overview", "account_opening":
		encoded, err := json.Marshal(map[string]any{"accounts": []map[string]any{projectRetirementEntry(data)}})
		if err != nil {
			return nil, err
		}
		return json.RawMessage(encoded), nil
	case "select_account":
		out := make([]map[string]any, 0, len(meta.Accounts))
		for _, acc := range meta.Accounts {
			if len(out) >= maxRetirementAccounts {
				break
			}
			id := strings.TrimSpace(acc.ProductID)
			if id == "" {
				continue
			}
			itemRaw, itemErr := c.runJSON("retirement", "overview", "--product-id", id)
			if itemErr != nil {
				if errors.Is(itemErr, ErrNotLoggedIn) || errors.Is(itemErr, ErrMacLocked) || isSCRateLimited(itemErr) {
					break
				}
				continue
			}
			out = append(out, projectRetirementEntry(unwrapDataEnvelope(itemRaw)))
		}
		encoded, err := json.Marshal(map[string]any{"accounts": out})
		if err != nil {
			return nil, err
		}
		return json.RawMessage(encoded), nil
	default:
		return nil, nil
	}
}

type perfMatrixCacheEntry struct {
	FetchedAt time.Time       `json:"fetched_at"`
	Data      json.RawMessage `json:"data"`
}

func perfMatrixCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "emmlin", "perf-matrix-cache.json")
}

func loadPerfMatrixCache() map[string]perfMatrixCacheEntry {
	path := perfMatrixCachePath()
	if path == "" {
		return map[string]perfMatrixCacheEntry{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]perfMatrixCacheEntry{}
	}
	var cache map[string]perfMatrixCacheEntry
	if json.Unmarshal(data, &cache) != nil || cache == nil {
		return map[string]perfMatrixCacheEntry{}
	}
	return cache
}

func savePerfMatrixCache(cache map[string]perfMatrixCacheEntry) {
	path := perfMatrixCachePath()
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

func hasNonNullMatrix(data json.RawMessage) bool {
	var parsed struct {
		Matrix json.RawMessage `json:"matrix"`
	}
	if json.Unmarshal(data, &parsed) != nil {
		return false
	}
	trimmed := bytes.TrimSpace(parsed.Matrix)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

// PerformanceMatrix fetches read-only monthly, quarterly & yearly returns for a security (sc v1.4+).
func (c *Client) PerformanceMatrix(rawISIN string) (json.RawMessage, error) {
	if caps, err := c.Capabilities(); err == nil && len(caps.Commands) > 0 && !caps.Has("broker.performance-matrix") {
		return nil, nil
	}
	isin, ok := isValidISINCode(rawISIN)
	if !ok {
		return nil, fmt.Errorf("invalid ISIN %q", rawISIN)
	}
	raw, err := c.runJSON("broker", "performance-matrix", "--isin", isin)
	if err != nil {
		return nil, err
	}
	data := unwrapDataEnvelope(raw)
	if !hasNonNullMatrix(data) {
		return nil, nil
	}
	return data, nil
}

// PerformanceMatrices fetches & caches (24h locally) performance matrices for up to 25 fresh holdings per sync.
func (c *Client) PerformanceMatrices(isins []string) (json.RawMessage, error) {
	if caps, err := c.Capabilities(); err == nil && len(caps.Commands) > 0 && !caps.Has("broker.performance-matrix") {
		return nil, nil
	}
	seen := map[string]bool{}
	cache := loadPerfMatrixCache()
	now := time.Now().UTC()
	var items []json.RawMessage
	fetched := 0
	dirty := false

	for _, raw := range isins {
		isin, ok := isValidISINCode(raw)
		if !ok || seen[isin] {
			continue
		}
		seen[isin] = true

		if hit, found := cache[isin]; found && now.Sub(hit.FetchedAt) < perfMatrixCacheTTL {
			if hasNonNullMatrix(hit.Data) {
				items = append(items, hit.Data)
			}
			continue
		}
		if fetched >= maxPerfMatrixFetchSync {
			continue
		}
		fetched++
		data, err := c.PerformanceMatrix(isin)
		if err != nil {
			if isUnrecognizedSCSubcommand(err) || errors.Is(err, ErrNotLoggedIn) || errors.Is(err, ErrMacLocked) || isSCRateLimited(err) {
				break
			}
			continue
		}
		cache[isin] = perfMatrixCacheEntry{FetchedAt: now, Data: data}
		dirty = true
		if len(data) > 0 && hasNonNullMatrix(data) {
			items = append(items, data)
		}
	}

	if dirty {
		savePerfMatrixCache(cache)
	}
	if len(items) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(map[string]any{"items": items})
	if err != nil {
		return nil, err
	}
	return json.RawMessage(encoded), nil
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
	return c.runJSON(c.brokerArgs("savings-plans")...)
}

// Watchlist reads the broker watchlist strictly read-only (never calls add/remove).
func (c *Client) Watchlist() (json.RawMessage, error) {
	return c.runJSON(c.brokerArgs("watchlist", "--include-year-to-date")...)
}

func (c *Client) allTransactions() ([]map[string]any, []map[string]any, error) {
	var items []map[string]any
	var cryptoItems []map[string]any
	cursor := ""
	cryptoCursor := ""
	seen := map[string]bool{}
	for page := 0; page < 40; page++ {
		args := c.brokerArgs("transactions", "--page-size", "100")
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
			raw, err := c.runJSONContext(ctx, c.brokerArgs("transaction", "details", "--transaction-id", id)...)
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
