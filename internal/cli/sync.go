package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/aiwillfixit/emmlin-cli/internal/config"
	"github.com/aiwillfixit/emmlin-cli/internal/sc"
	"github.com/aiwillfixit/emmlin-cli/internal/syncer"
)

func isTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

type termProgress struct {
	w       io.Writer
	tty     bool
	mu      sync.Mutex
	inLine  bool
	stepIdx int
}

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func newTermProgress(w io.Writer, tty bool) *termProgress {
	return &termProgress{w: w, tty: tty}
}

func (p *termProgress) Update(msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tty {
		frame := spinFrames[p.stepIdx%len(spinFrames)]
		p.stepIdx++
		fmt.Fprintf(p.w, "\r\033[K%s %s", frame, msg)
		p.inLine = true
	} else {
		fmt.Fprintf(p.w, "… %s\n", msg)
	}
}

func (p *termProgress) Done(msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tty && p.inLine {
		fmt.Fprintf(p.w, "\r\033[K✓ %s\n", msg)
		p.inLine = false
	} else {
		fmt.Fprintf(p.w, "✓ %s\n", msg)
	}
}

func (p *termProgress) Fail(msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tty && p.inLine {
		fmt.Fprintf(p.w, "\r\033[K✗ %s\n", msg)
		p.inLine = false
	} else {
		fmt.Fprintf(p.w, "✗ %s\n", msg)
	}
}

func runSync(args []string) error {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	quiet := fs.Bool("quiet", false, "Suppress progress output (only print final summary)")
	verbose := fs.Bool("verbose", false, "Always print step-by-step progress even when non-interactive")
	if err := fs.Parse(args); err != nil {
		return err
	}

	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}

	tty := isTerminal(os.Stderr)
	var rep syncer.Reporter
	if !*quiet && (tty || *verbose) {
		rep = newTermProgress(os.Stderr, tty)
	}

	firstSync := cfg.LastSyncAt == nil

	result, err := syncer.RunWithProgress(cfg, sc.New(cfg.SCPath), rep)
	if err != nil {
		reportSyncFailure(cfg, err)
		return err
	}

	now := time.Now().UTC()
	cfg.LastSyncAt = &now
	if err := cfg.Save(path); err != nil {
		return err
	}

	fmt.Printf("%s synced holdings=%d transactions=%d uploaded=%v\n",
		now.Local().Format(time.RFC3339), result.Holdings, result.Transactions, result.Uploaded)

	if firstSync && result.Uploaded && cfg.ServerURL != "" && !*quiet {
		settingsURL := strings.TrimRight(cfg.ServerURL, "/") + "/settings"
		fmt.Fprintf(os.Stderr, "\nTip: Check your tax country, allowance, church tax & tariff once so net-sale and tax values are accurate:\n  %s\n", settingsURL)
	}
	return nil
}

func reportSyncFailure(cfg config.Config, err error) {
	code, message := syncer.DescribeSyncError(err)
	if repErr := syncer.ReportSyncResult(cfg, false, code, message); repErr != nil {
		fmt.Fprintf(os.Stderr, "could not report sync status: %v\n", repErr)
	}
}
