#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat <<'USAGE'
Build and install Řízek Commander on this Mac.

Usage:
  scripts/install-local-mac.command [options]

Options:
  --install-dir PATH  Install into PATH instead of ~/Applications.
  --system            Install into /Applications.
  --skip-build        Install the existing "build/bin/Řízek Commander.app" bundle.
  --open              Open the app after installing it.
  -h, --help          Show this help.

Environment:
  RIZEK_INSTALL_DIR   Default install directory when --install-dir is omitted.
USAGE
}

# Any version within frontend/package.json engines.node; exact, so that two
# builds use the same one.
NODE_VERSION="26.15.1"
APP_BUNDLE_NAME="Řízek Commander.app"
STAGE_DIR=""
TARGET_APP=""

# Runs on every exit, also after Ctrl-C between the two moves below: puts the
# previous app back if the new one did not take its place.
clean_up_stage() {
  local previous="${STAGE_DIR}/previous/${APP_BUNDLE_NAME}"
  [[ -n "${STAGE_DIR}" ]] || return 0
  if [[ -e "${previous}" || -L "${previous}" ]] && [[ ! -e "${TARGET_APP}" && ! -L "${TARGET_APP}" ]]; then
    if ! mv "${previous}" "${TARGET_APP}"; then
      echo "Could not restore the previous app. It is in ${STAGE_DIR}/previous" >&2
      return 0
    fi
    echo "Restored the previous app." >&2
  fi
  rm -rf "${STAGE_DIR}" || echo "Could not remove ${STAGE_DIR}" >&2
  STAGE_DIR=""
}

finish() {
  local status=$?
  # A second Ctrl-C must not interrupt putting the previous app back.
  trap '' INT TERM HUP
  clean_up_stage
  trap - INT TERM HUP
  if [[ "${0}" == *.command && -t 0 && -z "${RIZEK_NO_PAUSE:-}" ]]; then
    printf '\nPress any key to close this window...'
    IFS= read -r -n 1 _
    printf '\n'
  fi
  exit "${status}"
}
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
trap finish EXIT

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "${SCRIPT_DIR}/.." && pwd)"
SOURCE_APP="${REPO_ROOT}/build/bin/${APP_BUNDLE_NAME}"
INSTALL_DIR="${RIZEK_INSTALL_DIR:-${HOME}/Applications}"
OPEN_APP=0
SKIP_BUILD=0

while (($#)); do
  case "$1" in
    --install-dir)
      if (($# < 2)); then
        echo "Missing path after --install-dir." >&2
        usage >&2
        exit 2
      fi
      INSTALL_DIR="$2"
      shift 2
      ;;
    --system)
      INSTALL_DIR="/Applications"
      shift
      ;;
    --skip-build)
      SKIP_BUILD=1
      shift
      ;;
    --open)
      OPEN_APP=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

if [[ "$(uname -s)" != "Darwin" ]]; then
  echo "This installer is only for macOS." >&2
  exit 1
fi

if ((SKIP_BUILD == 0)); then
  echo "Building Řízek Commander..."
  (
    cd "${REPO_ROOT}"
    # Wails loads Go type information before compiling. Use the repository's
    # toolchain so a newer system Go does not supply incompatible export data.
    GO_VERSION="$(awk '$1 == "go" { print $2; exit }' go.mod)"
    if [[ -z "${GO_VERSION}" ]]; then
      echo "Missing Go version in go.mod." >&2
      exit 1
    fi
    export GOTOOLCHAIN="go${GO_VERSION}"
    echo "Using $(go version)"
    NPM_PACKAGE="$(node -p "require('./frontend/package.json').packageManager")"
    if [[ ! "${NPM_PACKAGE}" =~ ^npm@[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
      echo "Missing exact npm version in frontend/package.json packageManager." >&2
      exit 1
    fi
    # Keep the CLI's Go type reader compatible with the application's toolchain.
    # Its dependencies are isolated from the application's runtime module.
    mkdir -p "${REPO_ROOT}/.bin"
    go -C tools/wails build -mod=readonly -o "${REPO_ROOT}/.bin/wails" github.com/wailsapp/wails/v2/cmd/wails
    # Put the pinned Node and npm on PATH for both Wails frontend
    # commands without replacing the user's global installations.
    npm exec --yes --package="node@${NODE_VERSION}" --package="${NPM_PACKAGE}" -- \
      bash -c 'echo "Using Node $(node --version) and npm $(npm --version)"; exec ./.bin/wails build'
  )
fi

if [[ ! -d "${SOURCE_APP}" ]]; then
  echo "Build output not found: ${SOURCE_APP}" >&2
  exit 1
fi

TARGET_APP="${INSTALL_DIR%/}/${APP_BUNDLE_NAME}"

echo "Installing ${TARGET_APP}..."
mkdir -p "${INSTALL_DIR}"
# Copy next to the target first: the installed app is only replaced once the
# new one is complete.
STAGE_DIR="$(mktemp -d "${INSTALL_DIR%/}/.rizek-install.XXXXXX")"
/usr/bin/ditto "${SOURCE_APP}" "${STAGE_DIR}/${APP_BUNDLE_NAME}"
/usr/bin/touch "${STAGE_DIR}/${APP_BUNDLE_NAME}"
if [[ -e "${TARGET_APP}" || -L "${TARGET_APP}" ]]; then
  mkdir "${STAGE_DIR}/previous"
  mv "${TARGET_APP}" "${STAGE_DIR}/previous/"
fi
mv "${STAGE_DIR}/${APP_BUNDLE_NAME}" "${TARGET_APP}"
clean_up_stage

echo "Installed Řízek Commander at ${TARGET_APP}"

if ((OPEN_APP == 1)); then
  /usr/bin/open "${TARGET_APP}"
fi
