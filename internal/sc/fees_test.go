package sc

import (
	"encoding/json"
	"testing"
)

func TestFeeAndTaxSumsComponents(t *testing.T) {
	raw := json.RawMessage(`{
		"data": {"result": {"security_trade": {
			"fee": null,
			"taxes": null,
			"trade_transaction_amounts": {
				"transaction_fee": 0.99,
				"venue_fee": 1,
				"crypto_spread_fee": null,
				"tax_amount": 2.5
			}
		}}}
	}`)
	fee, tax, okFee, okTax := feeAndTax(raw)
	if !okFee || fee != 1.99 {
		t.Fatalf("fee = %v ok=%v", fee, okFee)
	}
	if !okTax || tax != 2.5 {
		t.Fatalf("tax = %v ok=%v", tax, okTax)
	}
}

func TestFeeEligibleSkipsCash(t *testing.T) {
	if feeEligible(map[string]any{"id": "a", "security_transaction_type": "DISTRIBUTION"}) {
		t.Fatal("distributions have no order fee")
	}
	if !feeEligible(map[string]any{"id": "a", "security_transaction_type": "SAVINGS_PLAN"}) {
		t.Fatal("savings plans can carry a fee")
	}
	if feeEligible(map[string]any{"security_transaction_type": "SINGLE"}) {
		t.Fatal("missing id")
	}
}
