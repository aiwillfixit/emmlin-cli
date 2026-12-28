# emmlin-cli

Strictly **read-only**, **privacy-first**, open-source companion agent for [Emmlin](https://app.emmlin.com/) — the analytics, net-sale tax, FIFO lot, and chart cockpit for Scalable Capital traders.

> **Changelog / Was ist neu:** [English](CHANGELOG.md) · [Deutsch](CHANGELOG.de.md)

## How It Works

1. **Your Scalable login & 2FA stay strictly on your machine:** `emmlin-cli` wraps the official [Scalable Capital CLI (](https://github.com/ScalableCapital/scalable-cli)`sc`[)](https://github.com/ScalableCapital/scalable-cli) locally in `--local-read-only` mode. Your broker credentials never touch emmlin.
2. **Analytics only, zero personal data:** `emmlin-cli` reads only portfolio analytics (positions, transactions, etc.) and pushes a snapshot to your emmlin cockpit —0 personal data like name.
3. **Manual, scheduled, or live sync:** Run `emmlin sync` manually, enable scheduled background sync every 2 hours (`emmlin autostart install`), or opt into live mode (`emmlin autostart install --live`) to trigger syncs right from the Emmlin web dashboard.

## Quick Start (macOS, Linux & Windows)

### 1. Install the official Scalable CLI (`sc` / `scalable-cli.exe`)

Follow the official release instructions at [ScalableCapital/scalable-cli](https://github.com/ScalableCapital/scalable-cli/releases), then sign in strictly read-only:

```bash
sc login --local-read-only                  # macOS & Linux
.\scalable-cli.exe login --local-read-only  # Windows (PowerShell)
```

### 2. Install or update `emmlin`

Install (or update) the prebuilt binary with automatic SHA256 verification:

**macOS & Linux:**
```bash
curl -fsSL https://raw.githubusercontent.com/aiwillfixit/emmlin-cli/main/install.sh | sh
```

**Windows (PowerShell):**
```powershell
irm https://raw.githubusercontent.com/aiwillfixit/emmlin-cli/main/install.ps1 | iex
```
_(On Windows, `emmlin` automatically uses `scalable-cli.exe` to avoid colliding with Windows' built-in `sc.exe` Service Controller.)_

_(Alternatively, download a tarball manually from [GitHub Releases](https://github.com/aiwillfixit/emmlin-cli/releases), or build from source with_ `go install github.com/aiwillfixit/emmlin-cli/cmd/emmlin@latest`_.)_

### 3. Link your Emmlin account & run your first sync

```bash
emmlin login
emmlin sync
```

_(If_ `sc` _is installed outside your_ `PATH`_,_ `emmlin` _automatically checks common locations like_ `/opt/homebrew/bin` _and_ `~/.local/bin`_, or you can set_ `sc_path` _in_ `~/.config/emmlin/config.yaml` _/_ `EMMLIN_SC_PATH`_.)_

### 4. Enable automatic background sync (recommended)

Runs every **2 hours** via macOS `launchd` or Linux `systemd --user` (0 MB RAM between runs, no persistent connection, automatically catches up after laptop sleep, conservative rate-limit pacing):

```bash
emmlin autostart install          # scheduled every 2h (default)
# or opt into live mode (enables the "Sync now" button in the web dashboard):
emmlin autostart install --live
emmlin autostart status
```

To remove background sync later:

```bash
emmlin autostart uninstall
```

`emmlin` checks for newer releases automatically (every 5 minutes on `emmlin status` / `emmlin version`, every 24 hours on other commands; disable with `EMMLIN_NO_UPDATE_CHECK=1`, or run `emmlin update` anytime).

## Privacy & Double Read-Only Protection

- **Double Read-Only Protection:** In `--local-read-only` mode, Scalable's own CLI refuses any trading, order, cancellation, or account-modification command at the client level. On top of that, `emmlin-cli` itself contains **zero write or order commands** (enforced automatically in CI).
- **Zero Personal Data (PII) Collected:**
  - **No** real name (`firstName` / `lastName` from `sc whoami` are ignored and never parsed or sent).
  - **Hashed & peppered portfolio binding only:** To prevent accidental portfolio mix-ups, `emmlin-cli` computes a one-way, domain-separated local SHA-256 hash of the opaque portfolio/person ID before uploading — raw IDs never leave your device, and the Emmlin server additionally keys that hash with a secret server-side **HMAC-SHA256 pepper** before storing it.
  - **Revocable per-device sync tokens:** Stored locally with `0600` permissions in `~/.config/emmlin/config.yaml`. HTTP redirects are disabled so bearer tokens cannot leak to other hosts.

### Staying Completely Anonymous (Alias & Disposable Emails)

Emmlin uses **passwordless sign-up** on [app.emmlin.com](https://app.emmlin.com) (a 6-digit one-time email code, then device pairing via `emmlin login` — the CLI alone cannot create an account without browser approval). No real name, password, or personal details are required.

If you want maximum anonymity:

- **Recommended — persistent email alias:** Sign in with an anonymous relay/alias address (e.g. Apple _Hide My Email_, SimpleLogin, Proton Pass, Addy.io, or a dedicated pseudonymous inbox). Your real email address never touches Emmlin, while you keep permanent access.
- **Disposable emails work, with two caveats:** Disposable email domains are **not blocked** — any inbox that can receive the 6-digit OTP code works. However:
  1. Web sessions expire after **30 days** (or when switching browsers/devices). You can still reopen your cockpit using your `api_token` (`scy_live_…`) from `~/.config/emmlin/config.yaml`, but sensitive account actions (linking new devices, revoking tokens, immediate deletion) require an email session.
  2. On your first `emmlin sync`, your Scalable portfolio's one-way hash is bound to that Emmlin account to prevent duplicate accounts — you can configure automatic inactivity deletion (e.g. 3, 6, 12, or 24 months) in **Settings** so unused accounts clean themselves up automatically.

## Audit It Yourself — or Ask Your Own AI

You don't have to take our word for it. The entire CLI is intentionally small (~1,700 lines of plain Go with a single external dependency for YAML parsing) so **anyone can verify it in seconds** — manually or with your own AI assistant (ChatGPT, Claude, Gemini, Cursor, Copilot, etc.):

1. **Quick terminal check** — inspect every single `sc` invocation in the entire codebase:
   ```bash
     grep -rn "runJSON" internal/sc/
   ```
2. **Audit with your own AI** — clone/download this repo (or point your AI coding tool at it) and paste:
   > _"Audit this Go repository for security and privacy: (1) List every_ `sc` _command it executes and verify none of them can place, modify, or cancel orders or change account settings. (2) Check every field sent in the HTTP upload payload and verify no credentials, real names, addresses, IBANs, or other PII are transmitted. (3) Check for hidden network endpoints or hardcoded secrets."_

### Complete List of Read-Only `sc` Commands Used (`internal/sc/client.go`)

- `sc whoami --json` _(read-only session check + local SHA-256 hash; names/emails discarded)_
- `sc broker portfolios --json` _(local SHA-256 hash only)_
- `sc broker overview --json`
- `sc broker cash-breakdown --json`
- `sc broker holdings [--include-year-to-date] --json` _(`--include-year-to-date` enabled automatically on sc v1.5+)_
- `sc broker transactions --page-size 100 --json` & `sc broker transaction details --transaction-id <id> --json`
- `sc broker chart --timeframe max --json`
- `sc broker candlesticks --isin <isin> --timeframe <tf> --json`
- `sc broker savings-plans --json`
- `sc broker watchlist --include-year-to-date --json`
- `sc quotes --isin <isins> --json` _(v1.4+, read-only batch quotes up to 100 ISINs for prices & spreads)_
- `sc broker performance-matrix --isin <isin> --json` _(v1.4+, read-only monthly/quarterly/yearly returns, 24h local cache)_
- `sc wealth portfolios --json` & `sc wealth overview --portfolio-id <id> --json` _(v1.4+, read-only valuation; portfolio ID hashed locally)_
- `sc retirement overview [--product-id <id>] --json` _(v1.5+, read-only Standard/Self-Directed Retirement overview; product ID hashed locally)_
- `sc overnight --json` & `sc overnight transactions --page-size 100 --json`

## Multi-Portfolio & Scalable Junior Depots

Scalable Capital's `sc broker portfolios` discovery currently lists only `SINGLE` personal portfolios and hides **Junior depots**. However, the official `sc` CLI natively supports reading them via `--portfolio-id <PORTFOLIO_ID>`.

You can add one or more Junior (or secondary) depots locally — `emmlin` keeps the raw `portfolioId` strictly on your machine and uploads only a local SHA-256 hash + your chosen label:

1. Open the Scalable web app in your browser and switch to the **Junior depot** (or secondary broker depot).
2. Copy the **`portfolioId`** value from the URL bar (e.g. `https://de.scalable.capital/broker?portfolioId=AbCdEf1234567890GhIjKl` → copy only `AbCdEf1234567890GhIjKl`).
3. Register it locally (use a nickname instead of your child's full name if you prefer):
   ```bash
   emmlin portfolio add AbCdEf1234567890GhIjKl --label "Junior 1" --kind junior
   ```
   _(For a second personal depot use `--kind broker`.)_
4. Run a sync:
   ```bash
   emmlin sync
   ```

Manage configured extra portfolios anytime:

```bash
emmlin portfolio list
emmlin portfolio remove "Junior 1"   # or remove by portfolioId
```

> **Privacy & Leaderboard isolation:** Raw `portfolioId` values are stored with `0600` permissions in `~/.config/emmlin/config.yaml` and never leave your device. In the Emmlin web app, extra portfolios appear in the sidebar switcher, stay completely excluded from public leaderboards, and support per-depot tax settings (e.g. own 1,000 € allowance or **NV-Bescheinigung / 0 % tax-exempt**).

## Sync Modes: Scheduled (Default) vs. Live (`--live`) — Pros & Cons

`emmlin` supports two background sync modes. **Scheduled mode is the default**; **Live mode is strictly opt-in**.

|                                        | Scheduled Mode _(Default)_                                                              | Live Mode _(Opt-in:_ `--live`_)_                                                                                                                                                                                                                                                                                                                                              |
| :------------------------------------- | :-------------------------------------------------------------------------------------- | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Setup**                              | `emmlin autostart install`                                                              | `emmlin autostart install --live` _(or_ `emmlin serve --live`_)_                                                                                                                                                                                                                                                                                                              |
| **How it works**                       | OS timer (`launchd` / `systemd`) runs `emmlin sync` every 2 hours and exits immediately | Keeps a lightweight background process with a unidirectional outbound HTTPS SSE stream (`GET /v1/sync/events`)                                                                                                                                                                                                                                                                |
| **Idle RAM / CPU**                     | **0 MB RAM / 0% CPU** between runs                                                      | ~10–15 MB RAM / ~0% CPU                                                                                                                                                                                                                                                                                                                                                       |
| **Open connection**                    | **None** (short HTTPS POST once every 2h)                                               | 1 outbound HTTPS stream (auto-reconnects with backoff)                                                                                                                                                                                                                                                                                                                        |
| **Remote "Sync now" button in web UI** | No (run `emmlin sync` locally when needed)                                              | **Yes** — trigger a sync from the Emmlin web dashboard (even on mobile while your computer is awake)                                                                                                                                                                                                                                                                          |
| **Security guarantees**                | Strict one-way push; server can never reach your machine                                | Still **100% read-only** & outbound-only (no open ports). The CLI hard-codes `readSyncEventStream` in `internal/cli/serve.go` to react **exclusively** to `event: sync_now` and `event: fetch_candles` (strictly validated 12-char alphanumeric ISIN only) — all other events/payloads are ignored, and a **5-minute client & server cooldown** protects Scalable rate limits |

### Which mode should you pick?

- **Choose Scheduled Mode (default)** if you prefer zero background processes, zero persistent network connections, and the simplest zero-trust posture.
- **Choose Live Mode (**`--live`**)** if you trade actively and want to click **"Sync now"** in the Emmlin web app right after executing an order without opening a terminal. You can switch back to scheduled mode anytime by re-running `emmlin autostart install` (without `--live`).

## Commands

| Command                                           | Description                                                                                            |
| :------------------------------------------------ | :----------------------------------------------------------------------------------------------------- |
| `emmlin login [--server URL]`                     | Link this device to your Emmlin account via browser approval                                           |
| `emmlin sync`                                     | Run a single read-only sync and upload to Emmlin                                                       |
| `emmlin portfolio add <ID> [--label NAME] [--kind junior\|broker]` | Add an extra read-only depot (e.g. Scalable Junior) locally (ID stays local & SHA-256 hashed) |
| `emmlin portfolio list` / `remove <ID\|NAME>`     | List or remove configured extra portfolios                                                             |
| `emmlin candles <ISIN>`                           | Fetch and upload read-only candlesticks for a single ISIN (e.g. a previously sold stock)               |
| `emmlin status`                                   | Show local config, live Emmlin auth check, resolved `sc` binary path, read-only session, and last sync |
| `emmlin autostart install [--interval 2h]`        | Install scheduled one-shot background sync (default, no persistent connection)                         |
| `emmlin autostart install --live [--interval 2h]` | Opt-in: install live daemon with outbound SSE stream for remote "Sync now"                             |
| `emmlin autostart status`                         | Inspect background sync mode, status, and log path                                                     |
| `emmlin autostart uninstall`                      | Stop and remove background sync                                                                        |
| `emmlin serve [--live] [--interval 2h]`           | Run periodic sync in the foreground (add `--live` for remote trigger stream)                           |
| `emmlin version`                                  | Show installed version                                                                                 |
| `emmlin update`                                   | Check for newer releases and print the update command                                                  |

## Docker (Windows / NAS / Headless Linux)

```bash
docker compose run --rm --entrypoint sh emmlin
# Inside container:
sc login --local-read-only
emmlin login --no-browser
emmlin sync
exit

docker compose up -d
```

## Development & Tests

```bash
go test -race ./...
go vet ./...
go build -o emmlin ./cmd/emmlin
```

## Disclaimer

Emmlin is an independent community project and is not affiliated with, endorsed by, or sponsored by Scalable Capital GmbH.

## License

MIT — see [LICENSE](LICENSE).
