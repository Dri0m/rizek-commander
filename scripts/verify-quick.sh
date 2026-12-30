#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "${SCRIPT_DIR}/.." && pwd)"

cd "${REPO_ROOT}"

if [[ -z "${GOTOOLCHAIN:-}" && -f go.mod ]]; then
  go_version="$(awk '$1 == "go" { print $2; exit }' go.mod)"
  if [[ -n "${go_version}" ]]; then
    export GOTOOLCHAIN="go${go_version}"
  fi
fi
export GOCACHE="${GOCACHE:-/private/tmp/rizek-gocache}"
if [[ -z "${GOMODCACHE:-}" && -d "${REPO_ROOT}/.gomodcache" ]]; then
  export GOMODCACHE="${REPO_ROOT}/.gomodcache"
fi

gofmt_output="$(gofmt -l $(git ls-files '*.go'))"
if [[ -n "${gofmt_output}" ]]; then
  echo "Go files need gofmt:" >&2
  echo "${gofmt_output}" >&2
  exit 1
fi

listed_go_packages="$(go list ./...)"
go_packages=()
while IFS= read -r package; do
  case "${package}" in
    ''|*/frontend/node_modules/*) ;;
    *) go_packages+=("${package}") ;;
  esac
done <<< "${listed_go_packages}"
if [[ ${#go_packages[@]} -eq 0 ]]; then
  echo "Go package discovery returned no repository packages" >&2
  exit 1
fi

go test "${go_packages[@]}"
go vet "${go_packages[@]}"

(
  cd frontend
  npm run check
  npm test
  npm run lint
  npm run stylelint
  npm run format:check
  npm run wailsjs:check
  npm run build
  npm audit --audit-level=low
)

git diff --check
