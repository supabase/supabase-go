#!/usr/bin/env bash
# Run the integration tests and example programs against a local Supabase
# stack, exactly as CI does. Always destroys the stack on exit, including on
# failure. The stack runs on the Supabase CLI's native runtime, as processes on
# this machine with no container engine. Requires a platform that runtime
# supports (see DEVELOPMENT.md, Integration tests) and curl. Run from the
# repository root.
#
# The Supabase CLI binary is the release the CLI's beta channel (the npm
# registry's beta dist-tag) names at run time, fetched from that GitHub
# release, verified against the SHA-256 in the release's checksums.txt and
# installed into Go's own bin directory (GOBIN, else GOPATH/bin) - writable, on
# the developer's PATH and outside the checkout, so a read-only working tree is
# fine. It needs no Node and keeps the CLI off the cspell npm manifest
# (unrelated tools). First-party: curl plus a checksum, no third-party action.
#
# The channel floats on purpose so that a CLI regression fails here before it
# reaches a stable CLI release (see decisions.md). If the new CLI changes the
# config schema then integration-testing/supabase/config.jsonc may also need
# to be updated.
set -euo pipefail

source "$(dirname "$0")/common.sh"
print_start_and_finish_times

SUPABASE_CLI_VERSION="$(curl -fsSL https://registry.npmjs.org/supabase/beta | jq -er '.version')"

case "$(uname -s)" in
  Linux) cli_os="linux" ;;
  Darwin) cli_os="darwin" ;;
  *) echo "Unsupported OS for the Supabase CLI: $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  aarch64 | arm64) cli_arch="arm64" ;;
  x86_64 | amd64) cli_arch="amd64" ;;
  *) echo "Unsupported architecture for the Supabase CLI: $(uname -m)" >&2; exit 1 ;;
esac
# One arm per platform the CLI's native runtime supports, ordered
# alphabetically.
case "${cli_os}_${cli_arch}" in
  darwin_arm64 | linux_amd64 | linux_arm64) ;;
  *) echo "The Supabase CLI's native runtime does not run on ${cli_os}_${cli_arch} - see DEVELOPMENT.md, Integration tests" >&2; exit 1 ;;
esac

# Go's own bin directory is the install target: GOBIN if set, else GOPATH/bin.
gobin="$(go env GOBIN)"
[[ -n "${gobin}" ]] || gobin="$(go env GOPATH)/bin"
SUPABASE_CLI="${gobin}/supabase"

# Fetch unless the beta channel's current version is already installed there.
if [[ ! -x "${SUPABASE_CLI}" ]] || [[ "$("${SUPABASE_CLI}" --version 2>/dev/null)" != "${SUPABASE_CLI_VERSION}" ]]; then
  archive="supabase_${SUPABASE_CLI_VERSION}_${cli_os}_${cli_arch}.tar.gz"
  release_url="https://github.com/supabase/cli/releases/download/v${SUPABASE_CLI_VERSION}"
  echo "==> installing Supabase CLI ${SUPABASE_CLI_VERSION} (beta channel) to ${gobin} (${cli_os}/${cli_arch})"
  mkdir -p "${gobin}"
  curl -fsSL -o "${gobin}/${archive}" "${release_url}/${archive}"
  # Verify the download against the release's checksum, looked up by archive
  # name, before trusting it.
  cli_sha256="$(curl -fsSL "${release_url}/checksums.txt" | awk -v archive="${archive}" '$2 == archive { print $1 }')"
  if ! [[ "${cli_sha256}" =~ ^[0-9a-f]{64}$ ]]; then
    echo "checksums.txt for v${SUPABASE_CLI_VERSION} does not carry exactly one SHA-256 for ${archive}." >&2
    rm -f "${gobin}/${archive}"
    exit 1
  fi
  # sha256sum on Linux, shasum on macOS (which ships no sha256sum by default).
  if command -v sha256sum >/dev/null 2>&1; then
    echo "${cli_sha256}  ${gobin}/${archive}" | sha256sum -c -
  else
    echo "${cli_sha256}  ${gobin}/${archive}" | shasum -a 256 -c -
  fi
  tar -xzf "${gobin}/${archive}" -C "${gobin}" supabase
  rm -f "${gobin}/${archive}"
  chmod +x "${SUPABASE_CLI}"
fi

echo "Integration Test..."

# The CLI is pointed at a disposable copy of the committed integration-testing/
# project directory, because it writes state (the service version lock, its
# lease and .gitignore entries) under supabase/ in whatever project it runs.
# The copy keeps the committed tree pristine by construction, and read-only
# checkouts (such as a read-only guest mount) work. The CLI identifies a stack
# by its project directory, so each run's copy starts a stack of its own.
# Every invocation names the copy by its absolute path, so the EXIT trap
# destroys that stack from whatever directory the script is in by then.
project_directory="$(mktemp -d)"
cp -R integration-testing/. "${project_directory}/"

cleanup() {
  echo "==> destroying local stack"
  "${SUPABASE_CLI}" --workdir "${project_directory}" stack destroy --yes || true
  rm -rf "${project_directory}"
}
trap 'cleanup; print_finish_time' EXIT

# --runtime native runs each service as a process on the host, where the CLI
# would otherwise take Docker wherever it answers, so no machine needs a
# container engine and every machine runs the stack the same way. --eager
# starts every enabled service before start returns and turns off the idle
# stop that would otherwise end a service after a minute without traffic.
echo "==> starting local stack (Supabase CLI $("${SUPABASE_CLI}" --version))"
"${SUPABASE_CLI}" --workdir "${project_directory}" start --runtime native --eager

# Read the stack's URL and keys for the tests. `status --env` prints
# KEY='value' lines quoted for the shell, and --output-format text keeps that
# form when the CLI detects a coding agent, which it would otherwise answer in
# JSON. PUBLISHABLE_KEY is the successor to the deprecated ANON_KEY. SECRET_KEY
# is the privileged counterpart. Neither is exported here: each is handed below
# only to the code whose posture holds it.
eval "$("${SUPABASE_CLI}" --workdir "${project_directory}" status --env --output-format text)"

# The modules with an adjacent integrationtest module, the root module as '.' -
# deliberately a curated subset of the workspace (core has none), so this is
# NOT derived from go.work like the build/lint/vuln lists are. Each
# integrationtest directory is its own non-published module outside the
# workspace, hence GOWORK=off with its replace directives resolving the SDK
# modules from the local tree.
modules=(. postgrest auth)

# Every package in an integrationtest module sits under one of two posture
# directories, and the stack's keys reach a package by that posture alone. An
# asuser package acts as a signed-in user: it gets the publishable key only,
# with SUPABASE_SECRET_KEY unset in its environment by `env -u` so a key
# exported by the developer's shell cannot leak in. An asproject package acts
# as the project: it gets both keys. A package under neither directory is
# refused here rather than run, so no test sits in an undeclared posture.
# Selection is the package boundary alone - every package `go list` finds,
# with no -run name filter - so a test can never be silently skipped by its
# name. The listing is captured before the loop so a failing `go list` stops
# the script under `set -e` instead of running nothing, and an empty array is
# never expanded, which bash 3.2 (macOS) refuses under `set -u`.
echo "==> running integration tests (-race)"
for module in "${modules[@]}"; do
  echo "==> ${module}"
  (
    cd "${module}/integrationtest"
    export GOWORK=off
    packages="$(go list ./...)"
    if [[ -z "${packages}" ]]; then
      echo "${module}/integrationtest: go list found no packages" >&2
      exit 1
    fi
    asuser_packages=()
    asproject_packages=()
    while IFS= read -r package; do
      case "${package}" in
        */integrationtest/asuser | */integrationtest/asuser/*) asuser_packages+=("${package}") ;;
        */integrationtest/asproject | */integrationtest/asproject/*) asproject_packages+=("${package}") ;;
        *)
          echo "${package}: an integration test package lives under asuser/ or asproject/ - see DEVELOPMENT.md, Integration tests" >&2
          exit 1
          ;;
      esac
    done <<< "${packages}"
    if [[ "${#asuser_packages[@]}" -gt 0 ]]; then
      echo "==> ${module}: as a signed-in user (publishable key only)"
      SUPABASE_URL="${API_URL}" \
      SUPABASE_PUBLISHABLE_KEY="${PUBLISHABLE_KEY}" \
        env -u SUPABASE_SECRET_KEY go test -v -race -shuffle=on "${asuser_packages[@]}"
    fi
    if [[ "${#asproject_packages[@]}" -gt 0 ]]; then
      echo "==> ${module}: as the project (secret key)"
      SUPABASE_URL="${API_URL}" \
      SUPABASE_PUBLISHABLE_KEY="${PUBLISHABLE_KEY}" \
      SUPABASE_SECRET_KEY="${SECRET_KEY}" \
        go test -v -race -shuffle=on "${asproject_packages[@]}"
    fi
  )
done

# Sign a new user up over the Auth REST API, as an application's own sign-up
# flow does, and print Auth's JSON answer. $1 is the email address and $2 the
# password.
#
# Every password this script signs a user up with is public, so sign_up must
# never reach a project other than the local stack.
sign_up() {
  curl --fail-with-body --silent --show-error \
    --header "apikey: ${PUBLISHABLE_KEY}" \
    --header "Content-Type: application/json" \
    --data "$(jq -cn --arg email "$1" --arg password "$2" '{email: $email, password: $password}')" \
    "${API_URL}/auth/v1/signup"
}

# A walkthrough under docs/ shows its example's main.go in full, then has the
# reader serve that program on localhost:8080 and call it with curl. The three
# helpers below take the same steps for the example in the current directory.
repository_root="$(pwd)"

# Fail with a diff unless the walkthrough's one Go code block matches main.go
# line for line. $1 is the walkthrough's path from the repository root.
check_walkthrough_shows_main() {
  local walkthrough="${repository_root}/$1" blocks
  blocks="$(grep -c '^```go$' "${walkthrough}" || true)"
  if [[ "${blocks}" -ne 1 ]]; then
    echo "$1 holds ${blocks} Go code blocks, where one is expected" >&2
    return 1
  fi
  if ! awk '/^```go$/ { inside = 1; next } inside && /^```$/ { exit } inside' "${walkthrough}" | diff -u - main.go; then
    echo "$1 must show main.go verbatim" >&2
    return 1
  fi
}

# Build the program and serve it in the background until the calling subshell
# exits, failing unless it answers on localhost:8080 within ten seconds.
serve_in_background() {
  if curl --silent --output /dev/null http://localhost:8080/; then
    echo "localhost:8080 is already in use" >&2
    return 1
  fi
  build_directory="$(mktemp -d)"
  server_pid=""
  trap 'if [[ -n "${server_pid}" ]]; then kill "${server_pid}" 2>/dev/null || true; wait "${server_pid}" 2>/dev/null || true; fi; rm -rf "${build_directory}"' EXIT
  go build -o "${build_directory}/server" .
  "${build_directory}/server" &
  server_pid=$!
  for _ in $(seq 50); do
    if curl --silent --output /dev/null http://localhost:8080/; then
      return 0
    fi
    sleep 0.2
  done
  echo "nothing answered on localhost:8080" >&2
  return 1
}

# Call the served program with a user's access token, failing unless it
# answers with the expected status and body. $1 is the path, $2 the access
# token, $3 the status and $4 the body without its trailing newline.
expect_answer() {
  local answer expected="$4"$'\n'"$3"
  answer="$(curl --silent --show-error --write-out '%{http_code}' \
    --header "Authorization: Bearer $2" "http://localhost:8080$1")"
  if [[ "${answer}" != "${expected}" ]]; then
    printf 'GET %s answered:\n%s\nwhere the walkthrough expects:\n%s\n' "$1" "${answer}" "${expected}" >&2
    return 1
  fi
}

# The example programs are consumer-shaped documentation: each must actually
# run against the stack, not merely compile, so a drifted example fails here
# rather than in a reader's hands. Each is handed the one key its posture
# holds, as its own documentation states: the operator tool the secret key,
# every other example the publishable key.
echo "==> running example programs"
for example in $(enumerate_example_modules); do
  echo "==> ${example}"
  (
    cd "${example}"
    export GOWORK=off SUPABASE_URL="${API_URL}"
    case "${example}" in
      examples/admin-provisioning)
        # The operator tool does one lifecycle stage per invocation, so the
        # harness walks all three verbs in order.
        export SUPABASE_SECRET_KEY="${SECRET_KEY}"
        user="provisioning-$(date +%s)-$$@example.com"
        go run . onboard "${user}"
        go run . reconcile
        go run . offboard "${user}"
        ;;
      examples/auth-session-service)
        # The service signs in as an account its operator created, so the
        # harness registers one first.
        export SUPABASE_PUBLISHABLE_KEY="${PUBLISHABLE_KEY}"
        export SERVICE_EMAIL="service-$(date +%s)-$$@example.com"
        export SERVICE_PASSWORD="service-password-$$"
        sign_up "${SERVICE_EMAIL}" "${SERVICE_PASSWORD}" > /dev/null
        go run . -run-for=3s
        ;;
      examples/rls-backend)
        # The RLS walkthrough's backend, called as in the walkthrough's step 4:
        # Maria reads her own practice log and Wei reads none. The walkthrough
        # inserts Maria's row as the postgres role, and here Maria inserts it
        # under her own token, which the integration schema's policies allow.
        check_walkthrough_shows_main "docs/RLS Walkthrough.md"
        export SUPABASE_PROJECT_URL="${API_URL}" SUPABASE_PUBLISHABLE_KEY="${PUBLISHABLE_KEY}"
        serve_in_background
        maria="$(sign_up "maria-$(date +%s)-$$@example.com" example-password)"
        maria_token="$(jq -er '.access_token' <<< "${maria}")"
        curl --fail-with-body --silent --show-error --output /dev/null \
          --header "apikey: ${PUBLISHABLE_KEY}" \
          --header "Authorization: Bearer ${maria_token}" \
          --header "Content-Type: application/json" \
          --data "$(jq -c '{user_id: .user.id, piece: "Prelude in C", minutes: 30}' <<< "${maria}")" \
          "${API_URL}/rest/v1/practice_logs"
        expect_answer /practice-logs "${maria_token}" 200 '[{"piece":"Prelude in C","minutes":30}]'
        wei="$(sign_up "wei-$(date +%s)-$$@example.com" example-password)"
        wei_token="$(jq -er '.access_token' <<< "${wei}")"
        expect_answer /practice-logs "${wei_token}" 200 '[]'
        ;;
      examples/premium-access-api)
        # The Premium Access walkthrough's API, called as in the walkthrough's
        # step 3: one token is refused before the upgrade, served after it and
        # refused again after sign-out. The upgrade takes the secret key, which
        # the API is never handed.
        check_walkthrough_shows_main "docs/Premium Access Walkthrough.md"
        export SUPABASE_PROJECT_URL="${API_URL}" SUPABASE_PUBLISHABLE_KEY="${PUBLISHABLE_KEY}"
        serve_in_background
        sidney="$(sign_up "sidney-$(date +%s)-$$@example.com" example-password)"
        sidney_token="$(jq -er '.access_token' <<< "${sidney}")"
        sidney_id="$(jq -er '.user.id' <<< "${sidney}")"
        expect_answer /backing-tracks "${sidney_token}" 403 'premium plan required'
        curl --fail-with-body --silent --show-error --output /dev/null --request PUT \
          --header "apikey: ${SECRET_KEY}" \
          --header "Content-Type: application/json" \
          --data '{"app_metadata": {"plan": "premium"}}' \
          "${API_URL}/auth/v1/admin/users/${sidney_id}"
        expect_answer /backing-tracks "${sidney_token}" 200 '[{"piece":"Prelude in C","tempo":72},{"piece":"Moonlight Sonata","tempo":54}]'
        curl --fail-with-body --silent --show-error --output /dev/null --request POST \
          --header "apikey: ${PUBLISHABLE_KEY}" \
          --header "Authorization: Bearer ${sidney_token}" \
          "${API_URL}/auth/v1/logout"
        expect_answer /backing-tracks "${sidney_token}" 401 'invalid token'
        ;;
      *)
        export SUPABASE_PUBLISHABLE_KEY="${PUBLISHABLE_KEY}"
        go run .
        ;;
    esac
  )
done

echo "✅ Integration Test Passed."
