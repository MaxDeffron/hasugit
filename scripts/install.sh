#!/usr/bin/env bash
# HasuGit (hgit) installer & uninstaller for Linux, WSL, and macOS.
# Zero network calls. No root/sudo required.
#
# Usage:
#   ./scripts/install.sh               Install (builds with go if present, else uses dist/<os>-<arch>/hgit)
#   ./scripts/install.sh --no-rc       Install binaries without editing ~/.bashrc or ~/.zshrc
#   ./scripts/install.sh --uninstall   Remove installed binaries and shell rc blocks
#   HASUGIT_HOME=/custom/path ./scripts/install.sh

set -euo pipefail

HASUGIT_HOME="${HASUGIT_HOME:-$HOME/.local/share/hasugit}"
BIN_DIR="$HASUGIT_HOME/bin"
SHIM_DIR="$HASUGIT_HOME/shim"
BLOCK_START="# >>> hasugit >>>"
BLOCK_END="# <<< hasugit <<<"

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

UNINSTALL=0
NO_RC=0

usage() {
    cat <<'EOF'
Usage: scripts/install.sh [options]

Options:
  --uninstall    Remove installed binaries and ~/.bashrc / ~/.zshrc blocks
  --no-rc        Do not modify shell rc files (~/.bashrc, ~/.zshrc)
  -h, --help     Show this help message

Environment:
  HASUGIT_HOME   Install prefix (default: ~/.local/share/hasugit)
EOF
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --uninstall) UNINSTALL=1 ;;
        --no-rc)     NO_RC=1 ;;
        -h|--help)   usage; exit 0 ;;
        *)
            echo "Error: unknown option '$1'" >&2
            usage >&2
            exit 1
            ;;
    esac
    shift
done

step() { printf '==> %s\n' "$*"; }
note() { printf '    %s\n' "$*"; }
warn() { printf 'WARNING: %s\n' "$*" >&2; }

is_wsl() {
    if [ -n "${WSL_DISTRO_NAME:-}" ] || [ -n "${WSL_INTEROP:-}" ]; then
        return 0
    fi
    if [ -r /proc/version ] && grep -qiE '(microsoft|wsl)' /proc/version 2>/dev/null; then
        return 0
    fi
    return 1
}

detect_platform() {
    local uname_s uname_m
    uname_s="$(uname -s)"
    uname_m="$(uname -m)"

    case "$uname_s" in
        Linux*)  PLATFORM_OS="linux" ;;
        Darwin*) PLATFORM_OS="darwin" ;;
        MINGW*|MSYS*|CYGWIN*)
            echo "Error: detected Windows shell ($uname_s). Use scripts/install.ps1 from PowerShell instead." >&2
            exit 1
            ;;
        *)
            echo "Error: unsupported OS '$uname_s'." >&2
            exit 1
            ;;
    esac

    case "$uname_m" in
        x86_64|amd64)   PLATFORM_ARCH="amd64" ;;
        aarch64|arm64)  PLATFORM_ARCH="arm64" ;;
        *)
            echo "Error: unsupported CPU architecture '$uname_m'." >&2
            exit 1
            ;;
    esac
}

# Escape a string for safe inclusion inside POSIX single quotes.
sh_single_quote() {
    printf "%s" "$1" | sed "s/'/'\\\\''/g"
}

remove_hasu_block() {
    local rc_file="$1"
    [ -f "$rc_file" ] || return 0
    if ! grep -Fqx "$BLOCK_START" "$rc_file" 2>/dev/null; then
        return 0
    fi

    local tmp
    tmp="$(mktemp "${TMPDIR:-/tmp}/hasugit-rc.XXXXXX")"
    awk -v start="$BLOCK_START" -v end="$BLOCK_END" '
        $0 == start { skip = 1; next }
        skip && $0 == end { skip = 0; next }
        !skip { print }
    ' "$rc_file" > "$tmp"
    # Redirect into the target so file permissions and dotfiles symlinks are preserved.
    cat "$tmp" > "$rc_file"
    rm -f "$tmp"
    return 0
}

install_hasu_block() {
    local rc_file="$1"
    local escaped_home
    escaped_home="$(sh_single_quote "$HASUGIT_HOME")"

    if [ -f "$rc_file" ]; then
        remove_hasu_block "$rc_file"
        # Ensure existing file ends with a newline before appending.
        if [ -s "$rc_file" ] && [ "$(tail -c 1 "$rc_file" | wc -l)" -eq 0 ]; then
            printf '\n' >> "$rc_file"
        fi
    else
        mkdir -p "$(dirname "$rc_file")"
        : > "$rc_file"
    fi

    cat >> "$rc_file" <<EOF
$BLOCK_START
# Managed by HasuGit scripts/install.sh. Remove with: install.sh --uninstall
export HASUGIT_HOME='$escaped_home'
if [ -x "\$HASUGIT_HOME/shim/git" ]; then
    case "\$PATH" in
        "\$HASUGIT_HOME/shim:"*) ;;
        *) export PATH="\$HASUGIT_HOME/shim:\$HASUGIT_HOME/bin:\$PATH" ;;
    esac
fi
$BLOCK_END
EOF
    note "updated shell rc: $rc_file"
}

install_binary() {
    local src="$1"
    local dst="$2"
    local tmp="${dst}.tmp.$$"
    cp "$src" "$tmp"
    chmod 0755 "$tmp"
    mv -f "$tmp" "$dst"
}

# --- Uninstall -------------------------------------------------------------------------------

if [ "$UNINSTALL" -eq 1 ]; then
    step "Uninstalling HasuGit from $HASUGIT_HOME"

    for rc in "$HOME/.bashrc" "$HOME/.zshrc"; do
        if [ -f "$rc" ] && grep -Fqx "$BLOCK_START" "$rc" 2>/dev/null; then
            remove_hasu_block "$rc"
            note "removed HasuGit block from $rc"
        fi
    done

    for f in "$BIN_DIR/hgit" "$SHIM_DIR/git"; do
        if [ -e "$f" ] || [ -L "$f" ]; then
            rm -f "$f"
            note "deleted $f"
        fi
    done

    # Remove directories only if empty.
    for d in "$SHIM_DIR" "$BIN_DIR" "$HASUGIT_HOME"; do
        rmdir "$d" 2>/dev/null || true
    done

    printf '\n'
    echo "HasuGit uninstalled. Per-project files (.hasugit.json, .hasu-git/) were left untouched;"
    echo "delete them manually in any project where you no longer want them."
    echo "Open a new terminal tab (or re-source your shell rc) for PATH changes to take effect."
    exit 0
fi

# --- Install ---------------------------------------------------------------------------------

detect_platform
step "Installing HasuGit ($PLATFORM_OS/$PLATFORM_ARCH) to $HASUGIT_HOME"
mkdir -p "$BIN_DIR" "$SHIM_DIR"

TMP_BUILD_BIN=""
cleanup() {
    if [ -n "$TMP_BUILD_BIN" ] && [ -f "$TMP_BUILD_BIN" ]; then
        rm -f "$TMP_BUILD_BIN"
    fi
}
trap cleanup EXIT

if command -v go >/dev/null 2>&1 && [ -d "$REPO_ROOT/cmd/hgit" ]; then
    step "Building hgit from source with $(command -v go)"
    TMP_BUILD_BIN="$(mktemp "${TMPDIR:-/tmp}/hasugit-build.XXXXXX")"
    (
        cd "$REPO_ROOT"
        CGO_ENABLED=0 GOOS="$PLATFORM_OS" GOARCH="$PLATFORM_ARCH" \
            go build -trimpath -ldflags="-s -w" -o "$TMP_BUILD_BIN" ./cmd/hgit
    )
    install_binary "$TMP_BUILD_BIN" "$BIN_DIR/hgit"
    note "installed $BIN_DIR/hgit"
else
    PREBUILT="$REPO_ROOT/dist/${PLATFORM_OS}-${PLATFORM_ARCH}/hgit"
    if [ ! -f "$PREBUILT" ]; then
        echo "Error: 'go' is not installed and prebuilt binary not found at $PREBUILT" >&2
        echo "Install Go (https://go.dev/dl/) or run scripts/build.ps1 to generate dist/${PLATFORM_OS}-${PLATFORM_ARCH}/hgit." >&2
        exit 1
    fi
    step "Go not found; using prebuilt $PREBUILT"
    install_binary "$PREBUILT" "$BIN_DIR/hgit"
    note "installed $BIN_DIR/hgit"
fi

step "Installing transparent git shim to $SHIM_DIR"
# Unlink any existing shim first so replacing a running binary never hits ETXTBSY.
rm -f "$SHIM_DIR/git"
if ! "$BIN_DIR/hgit" shim install --dir "$SHIM_DIR" >/dev/null 2>&1 || [ ! -x "$SHIM_DIR/git" ]; then
    install_binary "$BIN_DIR/hgit" "$SHIM_DIR/git"
fi
chmod 0755 "$SHIM_DIR/git"
note "installed $SHIM_DIR/git"

UPDATED_RCS=()
if [ "$NO_RC" -eq 1 ]; then
    step "Skipping shell rc updates (--no-rc)"
else
    step "Updating shell rc files for multi-tab PATH setup"
    RC_TARGETS=()
    if [ -f "$HOME/.bashrc" ]; then
        RC_TARGETS+=("$HOME/.bashrc")
    fi
    if [ -f "$HOME/.zshrc" ]; then
        RC_TARGETS+=("$HOME/.zshrc")
    elif [ "$PLATFORM_OS" = "darwin" ] && [ "$(basename "${SHELL:-}")" = "zsh" ]; then
        RC_TARGETS+=("$HOME/.zshrc")
    fi

    if [ "${#RC_TARGETS[@]}" -eq 0 ]; then
        warn "neither ~/.bashrc nor ~/.zshrc exists; add this line to your shell's startup file:"
        note "export PATH=\"$SHIM_DIR:$BIN_DIR:\$PATH\""
    else
        for rc in "${RC_TARGETS[@]}"; do
            install_hasu_block "$rc"
            UPDATED_RCS+=("$rc")
        done
    fi
fi

printf '\n'
echo "HasuGit installed."
note "hgit : $BIN_DIR/hgit"
note "shim : $SHIM_DIR/git"

if is_wsl; then
    printf '\n'
    warn "WSL detected: the Windows git.exe shim does NOT apply inside WSL, and this Linux shim does NOT apply in Windows PowerShell/cmd. Run scripts/install.ps1 on Windows too if you use both."
    if ! command -v git >/dev/null 2>&1; then
        warn "native Linux 'git' was not found in PATH inside WSL. Install it (e.g. sudo apt install git)."
    fi
fi

printf '\n'
echo "Next steps:"
if [ "${#UPDATED_RCS[@]}" -gt 0 ]; then
    note "1. Open a NEW terminal tab, or run:  source \"${UPDATED_RCS[0]}\""
else
    note "1. Prepend the shim in your shell:   export PATH=\"$SHIM_DIR:$BIN_DIR:\$PATH\""
fi
note "2. Verify resolution:                which git   (should print $SHIM_DIR/git)"
note "3. In any project folder:            hgit init   (shadow mode by default)"
note "4. Folders without .hasugit.json pass straight through to real git."
printf '\n'
note "Uninstall: ./scripts/install.sh --uninstall"
