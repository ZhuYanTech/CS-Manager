#!/usr/bin/env bash
set -euo pipefail

: "${RUNNER_TEMP:?Run on a disposable Ubuntu runner}"

prepare_sandbox() {
  if /usr/bin/bwrap --unshare-user --ro-bind / / -- /bin/true; then return; fi
  if [[ "$1" == upstream ]]; then
    ./cs-manager-smoke.exe check-update | jq -e '.linux.SandboxIssue | length > 0'
  fi
  # Allow only the distribution's bubblewrap on the disposable GitHub VM.
  # Leave Ubuntu's global user namespace restrictions in place.
  [[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted ]] || exit 1
  printf '%s\n' 'abi <abi/4.0>,' 'include <tunables/global>' \
    'profile cs-manager-ci-bwrap /usr/bin/bwrap flags=(unconfined) {' \
    '  userns,' '}' > "$RUNNER_TEMP/bwrap.profile"
  sudo apparmor_parser -r "$RUNNER_TEMP/bwrap.profile"
  /usr/bin/bwrap --unshare-user --ro-bind / / -- /bin/true
}

test_pinned() {
  # Official 0.1.76 Linux x64, also pinned by workspaceassets.LinuxCLIHash.
  local sha=f13ccc0e22d92983f5fbf558360cd213cd8629694f00565aa09e281d03f058a0
  local file="${CS_TEST_PINNED_LINUX:-$RUNNER_TEMP/cs-fixtures/operon-linux-x64}"
  local report="$RUNNER_TEMP/pinned-tests.jsonl"
  if [[ ! -e "$file" ]]; then
    mkdir -p "$(dirname "$file")"
    local volume="$RUNNER_TEMP/linux-x64.tgz"
    curl --fail --silent --show-error --retry 3 --max-time 300 \
      'https://registry.npmjs.org/@zhuyan-tech/cs-runtime/-/cs-runtime-0.1.76-linux-x64.1.tgz' -o "$volume"
    tar -xOzf "$volume" package/{00,01,02,03}.part > "$file"
  fi
  printf '%s  %s\n' "$sha" "$file" | sha256sum --check -
  # The relay discovers an executable. Keep the archived input read-only.
  export CS_TEST_PINNED_LINUX="$RUNNER_TEMP/verified-claude-science"
  install -m 0500 "$file" "$CS_TEST_PINNED_LINUX"
  export CS_TEST_WSL_RELAY="$PWD/resources/wsl/manager-relay-linux-amd64"
  test -x "$CS_TEST_WSL_RELAY"
  prepare_sandbox pinned
  go test -json -count=1 -run '^TestPinned(Linux|LinuxSession|WSLSession)$' \
    ./internal/workspaceassets ./internal/linuxworkspace |
    tee "$report" | jq --unbuffered -j 'select(.Action == "output") | .Output'
  # go test exits successfully even when all selected tests skip or disappear.
  jq -se '[.[] | select(.Action == "pass" and .Test) | .Test] | sort ==
    ["TestPinnedLinux", "TestPinnedLinuxSession", "TestPinnedWSLSession"]' "$report" ||
    { echo "Missing or skipped pinned Linux / WSL tests" >&2; exit 1; }
}

test_upstream() {
  export HOME="$RUNNER_TEMP/cs-home" XDG_DATA_HOME="$RUNNER_TEMP/cs-data"
  mkdir -p "$HOME" "$XDG_DATA_HOME"
  ./cs-manager-smoke.exe install
  ./cs-manager-smoke.exe check-update | jq -e '
    .linux.ID == "ubuntu" and (.Installed.Version | length > 0) and
    .Installed.Version == .Latest and .Available == false and .linux.Active == false'
  prepare_sandbox upstream
  trap './cs-manager-smoke.exe stop' EXIT
  ./cs-manager-smoke.exe start
  ./cs-manager-smoke.exe check-update | jq -e '.linux.Active == true'
  ./cs-manager-smoke.exe stop
  trap - EXIT
  ./cs-manager-smoke.exe check-update | jq -e '.linux.Active == false'
}

case "${1:-}" in
  pinned) test_pinned ;;
  upstream) test_upstream ;;
  *) echo "Usage: $0 pinned|upstream" >&2; exit 2 ;;
esac
