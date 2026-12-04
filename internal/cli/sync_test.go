package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestTermProgressOutputFormats(t *testing.T) {
	var plain bytes.Buffer
	p := newTermProgress(&plain, false)
	p.Update("Fetching transactions (page 1 · 100 items)…")
	p.Done("Transactions loaded (100 items)")
	p.Fail("Upload failed")

	got := plain.String()
	for _, want := range []string{"… Fetching transactions", "✓ Transactions loaded (100 items)", "✗ Upload failed"} {
		if !strings.Contains(got, want) {
			t.Fatalf("plain output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\033[K") {
		t.Fatalf("non-TTY output must not emit ANSI escapes:\n%q", got)
	}

	var tty bytes.Buffer
	tp := newTermProgress(&tty, true)
	tp.Update("Fetching candlesticks (1/2 · 50%)…")
	tp.Done("Candlesticks ready")
	if !strings.Contains(tty.String(), "\r\033[K") || !strings.Contains(tty.String(), "✓ Candlesticks ready\n") {
		t.Fatalf("unexpected TTY progress output:\n%q", tty.String())
	}
}
