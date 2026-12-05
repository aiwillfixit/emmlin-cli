# emmlin-cli

Strictly **read-only**, open-source companion agent for [Emmlin](https://app.emmlin.com) — the analytics, net-sale tax, and chart cockpit for active Scalable Capital traders.

## Why `emmlin-cli` Depends on the Official Scalable CLI (`sc`)

`emmlin-cli` is a thin, read-only wrapper around the official [Scalable Capital CLI (`sc`)](https://github.com/ScalableCapital/scalable-cli). It **requires `sc` to be installed locally** on your machine — by design:

- **Your Scalable login & 2FA never touch Emmlin.** Authentication happens exclusively between your machine and Scalable Capital via the official `sc` binary.
- **Double Read-Only Protection:** Always sign in with:
  ```bash
  sc login --local-read-only
  ```
  In `--local-read-only` mode, Scalable's own CLI refuses any trading, order, cancellation, or account-modification command at the client level. On top of that, `emmlin-cli` itself contains **zero write or order commands** (enforced automatically in CI).

## Privacy: Zero Personal Data Collected

`emmlin-cli` only reads portfolio analytics data (positions, transactions, cash balances, savings plans, watchlist, overnight interest, and price candles). It **does not collect or transmit personal data (PII)**:

- **No** real name (`firstName` / `lastName` from `sc whoami` are ignored and never parsed or sent).
- **No** home address, phone number, tax ID, date of birth, IBAN, or Scalable account credentials.
- **Hashed device/portfolio binding only:** To prevent accidental portfolio mix-ups, `emmlin-cli` computes a one-way local SHA-256 hash of the opaque portfolio/person ID before uploading — raw IDs never leave your device.
- **Revocable per-device sync tokens:** Stored locally with `0600` permissions in `~/.config/emmlin/config.yaml`. HTTP redirects are disabled so bearer tokens cannot leak to other hosts.

### Staying Completely Anonymous (Alias & Disposable Emails)

Emmlin uses **passwordless sign-up** on [app.emmlin.com](https://app.emmlin.com) (a 6-digit one-time email code, then device pairing via `emmlin login` — the CLI alone cannot create an account without browser approval). No real name, password, or personal details are required.

If you want maximum anonymity:
- **Recommended — persistent email alias:** Sign in with an anonymous relay/alias address (e.g. Apple *Hide My Email*, SimpleLogin, Proton Pass, Addy.io, or a dedicated pseudonymous inbox). Your real email address never touches Emmlin, while you keep permanent access.
- **Disposable emails work, with two caveats:** Disposable email domains are **not blocked** — any inbox that can receive the 6-digit OTP code works. However:
  1. Web sessions expire after **30 days** (or when switching browsers/devices), after which you need a new OTP sent to that exact email address to log back in or delete your account.
  2. On your first `emmlin sync`, your Scalable portfolio's one-way hash is bound to that Emmlin account to prevent duplicate accounts — so you cannot simply re-link the same portfolio to a second disposable account without deleting the first one.

## Audit It Yourself — or Ask Your Own AI

You don't have to take our word for it. The entire CLI is intentionally small (~1,500 lines of plain Go with a single external dependency for YAML parsing) so **anyone can verify it in seconds** — manually or with your own AI assistant (ChatGPT, Claude, Gemini, Cursor, Copilot, etc.):

1. **Quick terminal check** — inspect every single `sc` invocation in the entire codebase:
   ```bash
   grep -rn "runJSON" internal/sc/
   ```
2. **Audit with your own AI** — clone/download this repo (or point your AI coding tool at it) and paste:
   > *"Audit this Go repository for security and privacy: (1) List every `sc` command it executes and verify none of them can place, modify, or cancel orders or change account settings. (2) Check every field sent in the HTTP upload payload and verify no credentials, real names, addresses, IBANs, or other PII are transmitted. (3) Check for hidden network endpoints or hardcoded secrets."*

### Complete List of Read-Only `sc` Commands Used (`internal/sc/client.go`)

- `sc whoami --json` *(read-only session check + local SHA-256 hash; names/emails discarded)*
- `sc broker portfolios --json` *(local SHA-256 hash only)*
- `sc broker overview --json`
- `sc broker cash-breakdown --json`
- `sc broker holdings --json`
- `sc broker transactions --page-size 100 --json` & `sc broker transaction details --transaction-id <id> --json`
- `sc broker chart --timeframe max --json`
- `sc broker candlesticks --isin <isin> --timeframe <tf> --json`
- `sc broker savings-plans --json`
- `sc broker watchlist --include-year-to-date --json`
- `sc overnight --json` & `sc overnight transactions --page-size 100 --json`

## Quick Start (macOS & Linux)

### 1. Install the official Scalable CLI (`sc`)
Follow the official release instructions at [ScalableCapital/scalable-cli](https://github.com/ScalableCapital/scalable-cli/releases), then sign in strictly read-only:

```bash
sc login --local-read-only
```

### 2. Install or update `emmlin`
Install (or update) the prebuilt macOS/Linux binary with automatic SHA256 verification:

```bash
curl -fsSL https://raw.githubusercontent.com/aiwillfixit/emmlin-cli/main/install.sh | sh
```

*(Alternatively, download a tarball manually from [GitHub Releases](https://github.com/aiwillfixit/emmlin-cli/releases), or build from source with `go install github.com/aiwillfixit/emmlin-cli/cmd/emmlin@latest`.)*

`emmlin` checks for newer releases at most once every 24 hours and prints the update command when a new version is available (disable with `EMMLIN_NO_UPDATE_CHECK=1`, or run `emmlin update` anytime).

### 3. Link your Emmlin account & run your first sync
```bash
emmlin login
emmlin sync
```

### 4. Enable automatic background sync (recommended)
Runs every **2 hours** via macOS `launchd` or Linux `systemd --user` (0 MB RAM between runs, no persistent connection, automatically catches up after laptop sleep, conservative rate-limit pacing):

```bash
emmlin autostart install
emmlin autostart status
```

To remove background sync later:
```bash
emmlin autostart uninstall
```

## Sync Modes: Scheduled (Default) vs. Live (`--live`) — Pros & Cons

`emmlin` supports two background sync modes. **Scheduled mode is the default**; **Live mode is strictly opt-in**.

| | Scheduled Mode *(Default)* | Live Mode *(Opt-in: `--live`)* |
| :--- | :--- | :--- |
| **Setup** | `emmlin autostart install` | `emmlin autostart install --live` *(or `emmlin serve --live`)* |
| **How it works** | OS timer (`launchd` / `systemd`) runs `emmlin sync` every 2 hours and exits immediately | Keeps a lightweight background process with a unidirectional outbound HTTPS SSE stream (`GET /v1/sync/events`) |
| **Idle RAM / CPU** | **0 MB RAM / 0% CPU** between runs | ~10–15 MB RAM / ~0% CPU |
| **Open connection** | **None** (short HTTPS POST once every 2h) | 1 outbound HTTPS stream (auto-reconnects with backoff) |
| **Remote "Sync now" button in web UI** | No (run `emmlin sync` locally when needed) | **Yes** — trigger a sync from the Emmlin web dashboard (even on mobile while your computer is awake) |
| **Security guarantees** | Strict one-way push; server can never reach your machine | Still **100% read-only** & outbound-only (no open ports). The CLI hard-codes `readSyncEventStream` in `internal/cli/serve.go` to react **exclusively** to `event: sync_now` and `event: fetch_candles` (strictly validated 12-char alphanumeric ISIN only) — all other events/payloads are ignored, and a **5-minute client & server cooldown** protects Scalable rate limits |

### Which mode should you pick?
- **Choose Scheduled Mode (default)** if you prefer zero background processes, zero persistent network connections, and the simplest zero-trust posture.
- **Choose Live Mode (`--live`)** if you trade actively and want to click **"Sync now"** in the Emmlin web app right after executing an order without opening a terminal. You can switch back to scheduled mode anytime by re-running `emmlin autostart install` (without `--live`).

## Commands

| Command | Description |
| :--- | :--- |
| `emmlin login [--server URL]` | Link this device to your Emmlin account via browser approval |
| `emmlin sync` | Run a single read-only sync and upload to Emmlin |
| `emmlin candles <ISIN>` | Fetch and upload read-only candlesticks for a single ISIN (e.g. a previously sold stock) |
| `emmlin status` | Show local config, `sc` read-only session status, and last sync |
| `emmlin autostart install [--interval 2h]` | Install scheduled one-shot background sync (default, no persistent connection) |
| `emmlin autostart install --live [--interval 2h]` | Opt-in: install live daemon with outbound SSE stream for remote "Sync now" |
| `emmlin autostart status` | Inspect background sync mode, status, and log path |
| `emmlin autostart uninstall` | Stop and remove background sync |
| `emmlin serve [--live] [--interval 2h]` | Run periodic sync in the foreground (add `--live` for remote trigger stream) |
| `emmlin version` | Show installed version |
| `emmlin update` | Check for newer releases and print the update command |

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
