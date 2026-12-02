# Security Policy

## Scope & Architecture

`emmlin-cli` is intentionally minimal and **strictly read-only**:

- It invokes only read-only subcommands of the official Scalable Capital CLI (`sc`), enforced by automated CI checks.
- It never handles your Scalable Capital password or 2FA secrets. Always authenticate with `sc login --local-read-only`.
- It never sends personal identity data (real names, addresses, IBANs, tax IDs) to Emmlin; account/portfolio binding uses one-way local SHA-256 hashes.
- Sync tokens are stored locally with `0600` permissions in `~/.config/emmlin/config.yaml` and HTTP redirects are rejected so bearer tokens cannot leak across hosts.

## Verifying Releases

Every release archive in [GitHub Releases](https://github.com/aiwillfixit/emmlin-cli/releases) includes:

1. **`SHA256SUMS`** — verified automatically by `install.sh`, or manually via `shasum -a 256 -c SHA256SUMS` / `sha256sum -c SHA256SUMS`.
2. **GitHub Build Provenance Attestation (SLSA)** — cryptographically proves the archive was built on GitHub Actions directly from this public repository:
   ```bash
   gh attestation verify emmlin_<version>_<os>_<arch>.tar.gz --repo aiwillfixit/emmlin-cli
   ```
3. **SSH-signed commits and release tags** (`Verified` badge on GitHub).

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.

Instead, use **GitHub Private Vulnerability Reporting** on this repository (`Security → Advisories → Report a vulnerability`), and we will respond promptly.
