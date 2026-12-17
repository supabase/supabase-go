#!/usr/bin/env bash
# Static-analysis suite across every module. Run by CI and locally, identically.
# Tool versions are checksum-pinned in the tool modules under tools/go; we build
# those pinned tools once, then run the binaries against each module.
#
# The suite does not run the fieldalignment analyzer.
# Struct fields are ordered for readers, in source and on pkg.go.dev, not for size.
# A struct is reordered for size only when its size is shown to matter.
set -euo pipefail

source "$(dirname "$0")/common.sh"
workspace_modules="$(enumerate_workspace_modules)"

echo "Lint..."

# Build the pinned tools standalone into a throwaway bin directory.
# We build/install with GOWORK=off so the workspace Go version (this SDK's
# consumer floor) does not interfere with the tool modules' own Go versions.
toolbin="$(mktemp -d)"
trap 'rm -rf "${toolbin}"' EXIT
(
  cd tools/go
  # sdkchecker is this repository's own code, so its tests run before it does.
  GOWORK=off go test ./sdkchecker/...
  GOWORK=off GOBIN="${toolbin}" go install \
    mvdan.cc/gofumpt \
    honnef.co/go/tools/cmd/staticcheck \
    github.com/kisielk/errcheck \
    github.com/mgechev/revive \
    golang.org/x/tools/go/analysis/passes/shadow/cmd/shadow \
    golang.org/x/tools/go/analysis/passes/reflectvaluecompare/cmd/reflectvaluecompare \
    ./sdkchecker
)
# gopls and gosec each build from a tool module of their own, whose go.mod
# says why.
(
  cd tools/go/gopls
  GOWORK=off GOBIN="${toolbin}" go install golang.org/x/tools/gopls
)
(
  cd tools/go/gosec
  GOWORK=off GOBIN="${toolbin}" go install github.com/securego/gosec/v2/cmd/gosec
)

# gosec runs every rule but these, each off for a reason:
# - G104, errors unchecked: errcheck runs the same check, with -blank.
# - G117, secrets in marshaled structs: an auth SDK marshals credentials by contract, as sign-in payloads and as the session state a store persists.
# Test files are scanned, as every other check scans them. A finding that is
# the design is suppressed where it stands, and a suppression must name its
# rule and its reason. -terse rather than -quiet, because a quiet run that
# finds nothing passes even when packages failed to load.
gosec_flags=(-terse -tests -exclude=G104,G117 -nosec-require-rules -nosec-require-justification)

# Run gosec over the package directories given, printing its text report.
# gosec skips an argument it cannot find without failing, so the run fails
# here when its JSON report counts no files analyzed.
run_gosec() {
  local report="${toolbin}/gosec-report.json"
  "${toolbin}/gosec" "${gosec_flags[@]}" -fmt=json -out="${report}" -stdout -verbose=text "$@"
  if ! jq -e '.Stats.files > 0' "${report}" > /dev/null; then
    echo "gosec analyzed no files." >&2
    return 1
  fi
}

# revive is given the repository's configuration by path. Left to find one
# itself, it reads a revive.toml from the contributor's home or XDG config
# directory, and the local gate would differ from CI's.
revive_config="$(pwd)/revive.toml"

# gofumpt, gosec and revive expand ./... by walking the filesystem, which does
# not stop at nested modules or honor a go.mod ignore directive, so each is
# handed the module's own Go files or package directories instead. The
# go-package-graph tools take ./... as the go command reads it.
for module in ${workspace_modules}; do
  echo "==> ${module}"
  (
    cd "${module}"
    unformatted="$(module_go_files | xargs "${toolbin}/gofumpt" -l)"
    if [ -n "${unformatted}" ]; then
      echo "gofumpt would reformat:"
      echo "${unformatted}"
      exit 1
    fi
    go vet ./...
    "${toolbin}/staticcheck" ./...
    "${toolbin}/errcheck" -blank ./...
    "${toolbin}/shadow" ./...
    "${toolbin}/reflectvaluecompare" ./...
    run_gosec $(module_package_dirs)
    "${toolbin}/revive" -config "${revive_config}" -set_exit_status $(module_package_dirs)
    # Every sdkchecker analyzer but commentwidth and linkwrap applies to the
    # published modules' non-test files. Those two run last, across every
    # module.
    "${toolbin}/sdkchecker" -test=false -commentwidth=false -linkwrap=false ./...
  )
done

# The adjacent test modules and example programs sit outside the workspace, so
# the loop above never reaches them. GOWORK=off lets the go command resolve
# each one the way its own replace directives declare.
for module in $(enumerate_adjacent_test_modules) $(enumerate_example_modules); do
  echo "==> ${module}"
  (
    cd "${module}"
    export GOWORK=off
    unformatted="$(module_go_files | xargs "${toolbin}/gofumpt" -l)"
    if [ -n "${unformatted}" ]; then
      echo "gofumpt would reformat:"
      echo "${unformatted}"
      exit 1
    fi
    go vet ./...
    "${toolbin}/staticcheck" ./...
    "${toolbin}/errcheck" -blank ./...
    "${toolbin}/shadow" ./...
    "${toolbin}/reflectvaluecompare" ./...
    run_gosec $(module_package_dirs)
    "${toolbin}/revive" -config "${revive_config}" -set_exit_status $(module_package_dirs)
  )
done

# gopls is the diagnostic engine behind VS Code and every other LSP editor, and
# its default analyzers cover ground none of the standalone linters above do
# (infertypeargs, for example). Failing the gate on its findings keeps CI and a
# contributor's editor in agreement. One invocation from the repository root
# covers every module: gopls loads the committed go.work workspace, the same
# view an IDE opened at the root sees. The file list is a filesystem walk: a
# check gate reads the disk, not the git index, which reports an unstaged
# rename's old path as still present and would feed gopls a ghost file. Pruned
# from the walk: top-level dot-directories, node_modules (npm tooling ships
# third-party .go files - the same subtree gofumpt excludes above)
# and user.transient (developer scratch space, per .gitignore).
# Like gofumpt above, gopls check reports findings without failing - it always
# exits zero - so fail on any output. The simplifier and unused-symbol
# analyzers (infertypeargs among them) report at information severity, below
# check's default warning-severity cutoff, and the modernizers and quick fixes
# report at hint severity, below that, so -severity=hint is required to fail on
# everything gopls reports in an editor.
echo "==> workspace-wide gopls check"
diagnostics="$(find . \( -path './.*' -o -name node_modules -o -name user.transient \) -prune -o -name '*.go' -print0 | xargs -0 "${toolbin}/gopls" check -severity=hint)"
if [ -n "${diagnostics}" ]; then
  echo "gopls check found:"
  echo "${diagnostics}"
  exit 1
fi

# sdkchecker's commentwidth and linkwrap analyzers apply to every Go file in
# every module, test files included, so they also visit the two modules no
# loop above does: telemetrytest and the tool module. A module with findings
# does not stop the check of the next, so one run reports every line.
echo "==> repository-wide comment layout check"
comment_layout_status=0
for module in ${workspace_modules}; do
  (cd "${module}" && "${toolbin}/sdkchecker" -commentwidth -linkwrap ./...) || comment_layout_status=1
done
for module in $(enumerate_consumer_shaped_modules) tools/go; do
  (cd "${module}" && GOWORK=off "${toolbin}/sdkchecker" -commentwidth -linkwrap ./...) || comment_layout_status=1
done
if [ "${comment_layout_status}" -ne 0 ]; then
  exit 1
fi

echo "✅ Lint Passed."
