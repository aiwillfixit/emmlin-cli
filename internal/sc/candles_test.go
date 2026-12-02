package sc

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseIdentityReadsLocalReadOnly(t *testing.T) {
	raw := json.RawMessage(`{"ok":true,"data":{"session":{"local_read_only":true}}}`)
	id, err := parseIdentity(raw)
	if err != nil {
		t.Fatal(err)
	}
	if id.Label != "authenticated" {
		t.Fatalf("label = %q", id.Label)
	}
	if id.LocalReadOnly == nil || !*id.LocalReadOnly {
		t.Fatalf("local_read_only = %v", id.LocalReadOnly)
	}
}

func TestHoldingRefsKeepsOpenPositionsByValue(t *testing.T) {
	raw := json.RawMessage(`{
		"data": {"result": {"items": [
			{"isin": "US0378331005", "quantity": 2, "valuation": 10},
			{"isin": "DE0000000001", "quantity": 0, "valuation": 99},
			{"instrument": {"isin": "IE00B4L5Y983"}, "shares": 3, "marketValue": 40},
			{"isin": "not-an-isin", "quantity": 1, "valuation": 5}
		], "crypto_items": [{"ticker": "BTC", "quantity": 1}]}}
	}`)
	refs := holdingRefs(raw)
	if len(refs) != 2 {
		t.Fatalf("refs = %#v", refs)
	}
	if refs[0].isin != "IE00B4L5Y983" || refs[1].isin != "US0378331005" {
		t.Fatalf("order = %#v", refs)
	}
}

func TestFreshCandleEntryRespectsTTL(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	cache := map[string]candleCacheEntry{
		"US0378331005": {FetchedAt: now.Add(-2 * time.Hour), Data: json.RawMessage(`{"ok":true}`)},
		"DE0007164600": {FetchedAt: now.Add(-7 * time.Hour), Data: json.RawMessage(`{"ok":true}`)},
	}
	if data, ok := freshCandleEntry(cache, "US0378331005", now); !ok || string(data) != `{"ok":true}` {
		t.Fatalf("expected fresh hit, got ok=%v data=%s", ok, string(data))
	}
	if _, ok := freshCandleEntry(cache, "DE0007164600", now); ok {
		t.Fatal("expected expired entry to miss")
	}
}
