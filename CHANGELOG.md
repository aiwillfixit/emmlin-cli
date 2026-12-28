# Changelog

**Language:** English · [Deutsch](CHANGELOG.de.md)

Release notes for both the open-source **`emmlin-cli`** agent and the **[Emmlin Web App](https://app.emmlin.com/)** (`app.emmlin.com`).

---

## Web App `v0.3.22 – v0.3.23` — 2026-12-28

### FIFO Allowance Optimizer v2, Junior Tax Isolation & Kid-Friendly Tooltips

**Web App (`v0.3.22 – v0.3.23`)**
- **FIFO Allowance Harvest Optimizer v2:** factors in live bid/ask spreads, roundtrip order fees (sell + rebuy), the **2026 Vorabpauschale deferral bonus** on accumulating ETFs, and optional loss-pot checkboxes (with guidance pointing to `Profile → Taxes` in Scalable). Overall losing positions are excluded, and each position chip shows a **suggested limit rebuy price** (with XETRA hours & BFH hints).
- **Junior depots & NV tax-exemption:** strict tax isolation — Junior depots never inherit the parents' remaining tax allowance or church tax (child default `€1,000` in DE, `0%` church tax). Tariff check (`FREE vs. PRIME+`), Wealth/Retirement cards, and (when NV tax-exempt is active) Vorabpauschale & allowance optimizer are cleanly hidden.
- **Kid-friendly tooltips (`?`):** plain-language explanations for portfolio value, profit/loss, fees, tax rate, child allowance, 30% ETF partial exemption, NV tax-exemption certificate, and watchlist columns across Junior depots and the `/shared` read-only view.
- **Comma decimal inputs & What's New modal:** unified comma (`,`) decimal formatting across all money inputs, an in-app bilingual What's New modal with step-by-step guides, and an updated sync timestamp after manual syncs.

#### How to check your allowance & loss pots before year-end
1. In the **Scalable app**, open **Profile → Taxes** to check your exact remaining allowance and whether any loss pots are above `€0.00`.
2. In Emmlin, open **Tax & Fees → Simulator**, enter your remaining allowance (e.g. `439,91`), and click **Calculate optimal** (leave loss-pot checkboxes unchecked if they are `0.00`).
3. Wait for the sell order to execute before rebuying, and consider a limit buy order during XETRA trading hours (`09:00–17:30`).

---

## CLI `v0.5.0` · Web App `v0.3.21` — 2026-12-27

### Multi-Portfolio, Scalable Junior Depots & Private Read-Only Share Links

**CLI (`emmlin-cli v0.5.0`)**
- Added multi-portfolio & Scalable Junior depot support via `emmlin portfolio add <ID> [--label "Junior 1"] [--kind junior|broker]`, `list`, and `remove <ID_OR_LABEL>`.
- Raw Scalable `portfolioId` values stay strictly local in `~/.config/emmlin/config.yaml` (`0600`) and are SHA-256 hashed on your device before syncing.
- Best-effort sync across your primary depot and all configured extra depots with shared candle and performance-matrix deduplication.

**Web App (`v0.3.21`)**
- **Depot switcher** in the sidebar and mobile header (shown automatically once you have more than one portfolio), with `Junior` and `NV · 0 % Steuer` badges.
- **Portfolios & Junior Depots** card in Settings: rename depots, switch `Junior` / `Broker` type, toggle **NV-Bescheinigung (0% capital gains tax)**, set per-depot remaining tax allowance overrides, and generate the local CLI command right in the browser (never sends the raw `portfolioId` to the server).
- **Private read-only share links for kids & family:** create an offline-generated QR code + link with an optional **4–8 digit PIN**, expiry (`Unlimited`, `30/90 days`, `1 year`), and an option to hide tax/sale calculators. Uses a scoped `HttpOnly` cookie, stores **zero child PII**, keeps the link encrypted at rest for anytime **QR / Link** reveal in Settings, and supports one-click revocation.
- Extra / Junior depots are strictly excluded from public community leaderboards.

#### How to set up a Junior / secondary depot
1. Update the CLI to `v0.5.0`:
   ```bash
   emmlin update
   ```
2. Log in to the **Scalable web app**, switch to the **Junior** (or secondary) depot, and copy the `portfolioId` value from the browser URL bar (e.g. `…?portfolioId=AbCdEf1234567890GhIjKl` → copy only `AbCdEf1234567890GhIjKl`).
3. Register the depot locally (or use the command generator in **Settings → Portfolios & Junior Depots**) and run a sync:
   ```bash
   emmlin portfolio add <PORTFOLIO_ID> --label "Junior 1" --kind junior
   emmlin sync
   ```
4. Reload Emmlin: the **depot switcher** now appears at the top of the sidebar. Optionally enable **NV-Bescheinigung (0% tax)** in **Settings → Portfolios & Junior Depots**.

#### How to share a Junior depot read-only with kids (QR code + PIN)
1. Open **Settings → Portfolios & Junior Depots** and click **Read-only share (QR / link)** on the Junior depot.
2. Optionally enter a label, a **4–8 digit PIN**, an expiry period, and keep **Hide tax & sale calculator** checked.
3. Click **Create QR & link** and scan the QR code on the child's phone or tablet. No child account, email, or personal data is stored — you can reveal or revoke the link anytime with one click.

---

## CLI `v0.4.0` · Web App `v0.3.19 – v0.3.20` — 2026-12-19 to 2026-12-27

### `scalable-cli v1.5.1`, Retirement, YTD Performance & Whole-Share Tax Rules

**CLI (`emmlin-cli v0.4.0`)**
- Added `scalable-cli v1.5.1` support: `sc retirement overview`, `sc broker holdings --include-year-to-date`, and clean `backend_graphql_error` handling.
- Added an OS-level single-instance lock for `emmlin serve` so only one daemon runs per config directory.
- Fixed the Homebrew upgrade hint to `brew upgrade scalablecapital/tap/scalable-cli`.

**Web App (`v0.3.19 – v0.3.20`)**
- **Scalable Retirement** overview card displaying total value, invested capital, cash, YTD/MAX returns, and withdrawal plan phase.
- **YTD return badges** on holdings in Depot and the Position Detail Drawer, plus a stale-quote indicator when `quote_timestamp_utc` is older than 96 hours.
- **Whole-share partial-sell rule** in the Tax Simulator and FIFO drawer: partial sells at Scalable are rounded to whole shares (fractional shares are only sold on a 100% full exit).
- **FIFO cross-ISIN swap carry-over** (e.g. Linde corporate re-domiciliation): carries original purchase lots across ISIN swaps and shows an informational swap banner instead of a misleading depot-transfer warning.

#### How to enable Retirement & YTD data
```bash
emmlin update
brew upgrade scalablecapital/tap/scalable-cli   # macOS (or download latest release on Linux/Windows)
emmlin sync
```

---

## CLI `v0.3.0` · Web App `v0.3.16 – v0.3.18` — 2026-12-07 to 2026-12-18

### `scalable-cli v1.4.0`, Windows Support, Bid/Ask Spreads & Wealth Overview

**CLI (`emmlin-cli v0.3.0`)**
- Added `scalable-cli v1.4.0` support: **Windows support** (`install.ps1` + automatic `scalable-cli.exe` lookup), batch quotes (bid/ask/spread), Scalable Wealth overview, security performance matrices, and `refresh_retryable` handling.
- Added local `sc capabilities` gating and automatic `scalable-cli` update notifications.
- Immediate reporting of missing `sc` sessions and local sync cooldowns so the browser sync button responds cleanly instead of hanging.

**Web App (`v0.3.16 – v0.3.18`)**
- **Bid/Ask & Spread** display in Depot holdings and Watchlist (with hover details and stale-quote flags).
- **Scalable Wealth** overview card and **Security Performance Matrix** (yearly, quarterly, and monthly returns) inside the Position Detail Drawer.
- Cent-precision tax allowance inputs and clear sync error/session feedback directly in the UI.

#### How to upgrade
```bash
emmlin update
brew upgrade scalablecapital/tap/scalable-cli   # macOS
```

---

## CLI `v0.2.x` · Web App `v0.3.6 – v0.3.15` — 2026-12-02 to 2026-12-07

### Exact FIFO Tax Optimizer, XETRA ISIN Catalog & GDPR Controls

**CLI (`emmlin-cli v0.2.1 – v0.2.3`)**
- Smart `sc` binary discovery across common paths, Emmlin token pre-flight checks, 5-minute update-check TTL on `status`/`version`, and clean home-relative (`~`) terminal output.

**Web App (`v0.3.6 – v0.3.15`)**
- **Exact FIFO Tax-Allowance Harvest Optimizer** with inline save and an explicit reminder to verify the exact allowance in the Scalable app (**Tax → Simulator**).
- **Tax-allowance progress strip** on Overview with a Q4 year-end tax-free sale reminder.
- Local **XETRA ISIN catalog** (~3,300 stocks & ETFs) powering instant autocomplete + on-demand Live-CLI chart loading with a centered spinner overlay.
- **Value (EUR) chart including dividends**, clean price-only charts (removed static volume bars), and **GDPR automatic inactivity deletion** (3, 6, 12, or 24 months) in Settings.

#### How to enable on-demand chart loading & browser Sync button
```bash
emmlin autostart install --live
```
