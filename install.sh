#!/bin/sh
set -eu

REPO="aiwillfixit/emmlin-cli"
BIN_NAME="emmlin"
INSTALL_DIR="${EMMLIN_INSTALL_DIR:-${INSTALL_DIR:-${HOME}/.local/bin}}"
NEEDS_SOURCE=false
PROFILE=""

need_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "error: required command '$1' not found" >&2
    exit 1
  fi
}

display_path() {
  case "$1" in
    "$HOME")   printf '~' ;;
    "$HOME"/*) printf '~/%s' "${1#"$HOME"/}" ;;
    *)         printf '%s' "$1" ;;
  esac
}

need_cmd curl
need_cmd tar

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
  darwin|linux) ;;
  *)
    echo "error: unsupported OS '$OS' (supported: macOS, Linux; on Windows use Docker or WSL2)" >&2
    exit 1
    ;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *)
    echo "error: unsupported architecture '$ARCH' (supported: amd64, arm64)" >&2
    exit 1
    ;;
esac

VERSION="${EMMLIN_VERSION:-}"
if [ -z "$VERSION" ]; then
  VERSION="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" \
    | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' \
    | head -n 1)"
fi

if [ -z "$VERSION" ]; then
  echo "error: could not determine latest release version from GitHub" >&2
  exit 1
fi

VER_NO_V="${VERSION#v}"
ARCHIVE="${BIN_NAME}_${VER_NO_V}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

echo "Downloading ${BIN_NAME} ${VERSION} (${OS}/${ARCH})..."
curl -fsSL -o "${TMP_DIR}/${ARCHIVE}" "${BASE_URL}/${ARCHIVE}"
curl -fsSL -o "${TMP_DIR}/SHA256SUMS" "${BASE_URL}/SHA256SUMS"

echo "Verifying SHA256 checksum..."
EXPECTED="$(awk -v f="${ARCHIVE}" 'NF == 2 && $2 == f { print $1; exit }' "${TMP_DIR}/SHA256SUMS" | tr '[:upper:]' '[:lower:]')"
if [ -z "$EXPECTED" ]; then
  echo "error: checksum entry for ${ARCHIVE} not found in SHA256SUMS" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TMP_DIR}/${ARCHIVE}" | awk '{print $1}' | tr '[:upper:]' '[:lower:]')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ARCHIVE}" | awk '{print $1}' | tr '[:upper:]' '[:lower:]')"
else
  echo "error: neither sha256sum nor shasum found to verify checksum" >&2
  exit 1
fi

if [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "error: SHA256 checksum mismatch!" >&2
  echo "  expected: $EXPECTED" >&2
  echo "  actual:   $ACTUAL" >&2
  exit 1
fi

tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "$TMP_DIR"

mkdir -p "$INSTALL_DIR"
TARGET="${INSTALL_DIR}/${BIN_NAME}"
install -m 0755 "${TMP_DIR}/${BIN_NAME}" "$TARGET"

setup_path() {
  case ":${PATH}:" in
    *":${INSTALL_DIR}:"*) return ;;
  esac

  SHELL_NAME="$(basename "${SHELL:-sh}")"
  case "$SHELL_NAME" in
    zsh)  PROFILE="${HOME}/.zshrc" ;;
    bash)
      if [ -f "${HOME}/.bashrc" ]; then
        PROFILE="${HOME}/.bashrc"
      else
        PROFILE="${HOME}/.bash_profile"
      fi
      ;;
    fish) PROFILE="${HOME}/.config/fish/config.fish" ;;
    *)    PROFILE="${HOME}/.profile" ;;
  esac

  if [ "$SHELL_NAME" = "fish" ]; then
    EXPORT_LINE="set -gx PATH \"${INSTALL_DIR}\" \$PATH"
  else
    EXPORT_LINE="export PATH=\"${INSTALL_DIR}:\$PATH\""
  fi

  if [ -f "$PROFILE" ] && awk -v dir="${INSTALL_DIR}" 'index($0, dir) > 0 { found=1; exit } END { exit !found }' "$PROFILE" 2>/dev/null; then
    NEEDS_SOURCE=true
    return
  fi

  mkdir -p "$(dirname "$PROFILE")"
  printf '\n# Added by emmlin installer\n%s\n' "$EXPORT_LINE" >> "$PROFILE"
  echo "Added $(display_path "$INSTALL_DIR") to PATH in $(display_path "$PROFILE")"
  NEEDS_SOURCE=true
}

setup_path

echo ""
echo "Installed ${BIN_NAME} ${VERSION} to $(display_path "$TARGET")"
"$TARGET" version
echo ""
if [ "$NEEDS_SOURCE" = "true" ] && [ -n "$PROFILE" ]; then
  echo "Run 'source $(display_path "$PROFILE")' or open a new terminal, then:"
fi
echo "  sc login --local-read-only"
echo "  emmlin login"
echo "  emmlin sync"
echo "  emmlin autostart install"
