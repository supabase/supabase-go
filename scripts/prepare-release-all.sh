#!/usr/bin/env bash
# Prepare a coordinated release of everything that has something to ship: each
# module with entries under its changelog's '## Unreleased' heading, plus any
# module the operator chooses to release solely so its pinned sibling requires
# carry the new versions to consumers through one `go get`, as the root client
# exists to do. Carrying is offered, never forced: a sibling require is a floor
# that minimal version selection resolves upward in consumer builds
# (go.dev/ref/mod#minimal-version-selection), so an unchanged module keeping an
# older pin stays correct, nothing goes stale and declining releases nothing.
#
# The operator stays the release gate. The script first gathers and presents
# the full picture: which modules release for their own changes (their
# unreleased entries printed, to help grade each bump), which release only to
# carry dependency upgrades and which stay put. It then prompts for each new
# version beneath the module's public API changes since its last release,
# shows the complete plan - versions, pins and the changelog sections it will
# write - and asks for confirmation before touching anything.
#
# For every released module whose sibling pins move it writes one 'Upgrades X
# from version Y to version Z.' bullet per upgraded sibling under '### Changed'
# in the module's '## Unreleased' section, creating the section for a module
# released only to carry upgrades, which has nothing else to say. The
# sibling's own changelog carries the substance, deliberately not repeated
# here, so readers (human or AI) follow the reference instead of trusting a
# copy. Those bullets are committed on their own, immediately before the
# module's prepare commit, so the commits of one module's release sit together
# and name only versions already prepared.
#
# Unlike scripts/prepare-release.sh - which this script drives once per
# released module, in dependency order - this script DOES commit.
# prepare-release.sh demands a clean tree, so a multi-module sequence needs
# the intermediate commits the manual procedure has the operator make, and
# this script makes exactly those commits with exactly the messages that
# procedure instructs. It never tags and never pushes: review the branch and
# open the release PR as RELEASING.md describes.
set -euo pipefail

source "$(dirname "$0")/common.sh"

zero_pseudo_version="v0.0.0-00010101000000-000000000000"
workspace_modules="$(enumerate_workspace_modules | sed 's|^\./||')"

# --- helpers ----------------------------------------------------------------

# Succeed when $1 equals one of the remaining arguments.
in_list() {
  local needle="$1" candidate
  shift
  for candidate in "$@"; do
    [ "${candidate}" = "${needle}" ] && return 0
  done
  return 1
}

# Print the version chosen for module $1, from the parallel arrays the
# prompting phase fills.
chosen_version() {
  local index
  for index in "${!chosen_modules[@]}"; do
    if [ "${chosen_modules[${index}]}" = "$1" ]; then
      printf '%s\n' "${chosen_versions[${index}]}"
      return 0
    fi
  done
  return 1
}

# Print the entry lines under a module's '## Unreleased' heading, trimmed of
# leading and trailing blank lines so they read cleanly at a prompt. $1 is
# the module directory.
print_unreleased_entries() {
  awk '
    $0 == "## Unreleased" { in_section = 1; next }
    /^## / { in_section = 0 }
    in_section { print }
  ' "$1/CHANGELOG.md" | awk '
    { lines[NR] = $0 }
    END {
      start = 1
      while (start <= NR && lines[start] ~ /^[[:space:]]*$/) start++
      end = NR
      while (end >= start && lines[end] ~ /^[[:space:]]*$/) end--
      for (i = start; i <= end; i++) print lines[i]
    }
  '
}

# Print the 'Upgrades' bullets module $1's release carries, one per sibling it
# requires that releases this run, from the version pinned today to the one
# chosen, or to the chosen one alone where today's pin is the zero
# pseudo-version of a sibling never released before. A module's own first
# release prints none, since there is no earlier release to upgrade from and
# its first entry is one description of the whole module. Reads the chosen
# versions, so it runs after the prompting phase.
upgrade_bullets_for() {
  local module="$1" dependency dependency_current
  [ -n "$(declared_module_versions "${module}")" ] || return 0
  while read -r dependency dependency_current; do
    in_list "${dependency}" "${release_modules[@]}" || continue
    if [ "${dependency_current}" = "${zero_pseudo_version}" ]; then
      echo "- Upgrades \`${dependency}\` to \`$(chosen_version "${dependency}")\`."
    else
      echo "- Upgrades \`${dependency}\` from \`${dependency_current}\` to \`$(chosen_version "${dependency}")\`."
    fi
  done < <(sibling_requires_of "${module}")
}

# --- guards ------------------------------------------------------------------

branch="$(git rev-parse --abbrev-ref HEAD)"
if [ "${branch}" = "main" ]; then
  echo "Refusing to prepare a release on main. Create a release branch first (a 'release/' prefix is preferred)." >&2
  exit 1
fi

if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "The working tree has staged or unstaged changes; commit or stash them first." >&2
  exit 1
fi

# --- gather ------------------------------------------------------------------

# Modules releasing for their own changes: a changelog with a well-formed,
# non-empty '## Unreleased' section. An empty section is a malformed state
# this script refuses to paper over, because prepare-release.sh would refuse
# it too, only later and part-way through a sequence.
direct_modules=()
for module in ${workspace_modules}; do
  headings="$(grep -cx '## Unreleased' "${module}/CHANGELOG.md" || true)"
  if [ "${headings}" -gt 1 ]; then
    echo "${module}/CHANGELOG.md has ${headings} '## Unreleased' sections; it needs at most one." >&2
    exit 1
  fi
  if [ "${headings}" -eq 1 ] && [ "$(unreleased_entry_lines "${module}")" -eq 0 ]; then
    echo "${module}/CHANGELOG.md has an empty '## Unreleased' section; fill it or remove it, then rerun." >&2
    exit 1
  fi
  if [ "$(unreleased_entry_lines "${module}")" -gt 0 ]; then
    direct_modules+=("${module}")
  fi
done

if [ "${#direct_modules[@]}" -eq 0 ]; then
  echo "Every module's changelog is quiet - nothing to release."
  exit 0
fi

# Dependency order over every workspace module, derived from the sibling
# requires rather than hard-coded, as the Release workflow derives it.
remaining=()
for module in ${workspace_modules}; do
  remaining+=("${module}")
done
all_ordered=()
while [ "${#remaining[@]}" -gt 0 ]; do
  progressed=0
  for index in "${!remaining[@]}"; do
    module="${remaining[${index}]}"
    ready=1
    for dependency in $(sibling_requires_of "${module}" | awk '{ print $1 }'); do
      if in_list "${dependency}" "${remaining[@]}"; then
        ready=0
        break
      fi
    done
    if [ "${ready}" -eq 1 ]; then
      all_ordered+=("${module}")
      unset 'remaining[index]'
      remaining=(${remaining[@]+"${remaining[@]}"})
      progressed=1
      break
    fi
  done
  if [ "${progressed}" -eq 0 ]; then
    echo "The sibling requires of (${remaining[*]}) form a cycle; modules must order." >&2
    exit 1
  fi
done

# A module requiring a releasing sibling may join to carry the upgraded pins,
# by the operator's choice and never out of necessity (see the header: floors,
# not freshness). Candidates are asked in dependency order, so declining one
# also stops any cascade it would have caused, and each prompt spells out what
# accepting ships so caution steers toward No, not toward a no-op release.
release_modules=("${direct_modules[@]}")
for module in "${all_ordered[@]}"; do
  in_list "${module}" "${release_modules[@]}" && continue
  triggers=""
  for dependency in $(sibling_requires_of "${module}" | awk '{ print $1 }'); do
    if in_list "${dependency}" "${release_modules[@]}"; then
      [ -n "${triggers}" ] && triggers="${triggers}, "
      triggers="${triggers}${dependency}"
    fi
  done
  [ -n "${triggers}" ] || continue
  echo
  echo "==> ${module} has nothing of its own to release, but modules it requires"
  echo "    (${triggers}) release this run."
  echo "    Skipping is safe. A pin is only a minimum: consumer builds still get the"
  echo "    newer versions whenever anything in the build asks for them, and an old"
  echo "    pin in ${module} never blocks that."
  echo "    Releasing ${module} changes nothing except its pins. That is worth doing"
  echo "    only if consumers should receive the new modules by upgrading ${module}"
  echo "    alone - true for the root client, rarely for anything else."
  if ! read -r -p "    Release ${module} for that reason? [y/N] " reply; then
    echo
    echo "Aborted at end of input - nothing changed." >&2
    exit 1
  fi
  case "${reply}" in
    y | Y) release_modules+=("${module}") ;;
    *) echo "    Skipping ${module}: dependents will pin it at its current version." ;;
  esac
done

ordered_modules=()
for module in "${all_ordered[@]}"; do
  in_list "${module}" "${release_modules[@]}" && ordered_modules+=("${module}")
done

# --- present -----------------------------------------------------------------

echo "Releasing for changes of their own:"
for module in "${ordered_modules[@]}"; do
  in_list "${module}" "${direct_modules[@]}" || continue
  current="$(declared_module_versions "${module}" | head -n 1)"
  echo "  ${module} (current ${current:-unreleased})"
done

echo
echo "Releasing only to carry dependency upgrades:"
transitive_named=0
for module in "${ordered_modules[@]}"; do
  in_list "${module}" "${direct_modules[@]}" && continue
  triggers=""
  for dependency in $(sibling_requires_of "${module}" | awk '{ print $1 }'); do
    in_list "${dependency}" "${release_modules[@]}" && triggers="${triggers} ${dependency}"
  done
  echo "  ${module} (requires:${triggers})"
  transitive_named=1
done
[ "${transitive_named}" -eq 0 ] && echo "  (none)"

echo
echo "Nothing to release:"
quiet_named=0
for module in ${workspace_modules}; do
  if ! in_list "${module}" "${release_modules[@]}"; then
    echo "  ${module} (stays $(declared_module_versions "${module}" | head -n 1))"
    quiet_named=1
  fi
done
[ "${quiet_named}" -eq 0 ] && echo "  (none)"

# --- choose versions ---------------------------------------------------------

# Each module's context prints at its own prompt rather than up front, so the
# operator grades one bump at a time without scrolling: unreleased entries for
# a module releasing its own changes, the upgrade lines being carried for a
# module releasing only to carry them (its dependencies' versions are already
# chosen, since prompting follows dependency order), then the module's public
# API changes since its current version, for a module released before.
chosen_modules=()
chosen_versions=()
for module in "${ordered_modules[@]}"; do
  current="$(declared_module_versions "${module}" | head -n 1)"
  echo
  if in_list "${module}" "${direct_modules[@]}"; then
    echo "==> ${module} (current ${current:-unreleased}), '## Unreleased' holds:"
    print_unreleased_entries "${module}" | sed 's/^./    &/'
  else
    echo "==> ${module} (current ${current:-unreleased}) releases only to carry:"
    while read -r dependency dependency_current; do
      in_list "${dependency}" "${release_modules[@]}" || continue
      echo "    ${dependency} ${dependency_current} -> $(chosen_version "${dependency}")"
    done < <(sibling_requires_of "${module}")
  fi
  if [ -n "${current}" ] && ! ./scripts/api-diff.sh "${module}" "${current}" | sed 's/^/    /'; then
    echo "Could not compare ${module} with ${current}, so stopping before anything is written." >&2
    exit 1
  fi
  while :; do
    if ! read -r -p "New version for ${module} (current ${current:-unreleased}): " candidate; then
      echo
      echo "Aborted at end of input - nothing changed." >&2
      exit 1
    fi
    if ! printf '%s' "${candidate}" | grep -Eq "$(semver_version_pattern)"; then
      echo "  '${candidate}' is not a SemVer tag version (want vX.Y.Z or vX.Y.Z-pre)." >&2
      continue
    fi
    if declared_module_versions "${module}" | grep -qx "${candidate}"; then
      echo "  ${module}/CHANGELOG.md already declares ${candidate}." >&2
      continue
    fi
    break
  done
  chosen_modules+=("${module}")
  chosen_versions+=("${candidate}")
done

# --- confirm -----------------------------------------------------------------

echo
echo "The plan, in dependency order:"
for module in "${ordered_modules[@]}"; do
  new_version="$(chosen_version "${module}")"
  current="$(declared_module_versions "${module}" | head -n 1)"
  echo
  echo "==> ${module}: ${current:-unreleased} -> ${new_version}"
  while read -r dependency dependency_current; do
    if in_list "${dependency}" "${release_modules[@]}"; then
      echo "    pins ${dependency} ${dependency_current} -> $(chosen_version "${dependency}")"
    else
      echo "    pins ${dependency} ${dependency_current} (unchanged)"
    fi
  done < <(sibling_requires_of "${module}")
  bullets="$(upgrade_bullets_for "${module}")"
  if [ -n "${bullets}" ]; then
    if [ "$(grep -cx '## Unreleased' "${module}/CHANGELOG.md")" -eq 0 ]; then
      echo "    writes ${module}/CHANGELOG.md '## Unreleased' section:"
    else
      echo "    adds to ${module}/CHANGELOG.md '## Unreleased' section, under '### Changed':"
    fi
    echo "${bullets}" | sed 's/^/      /'
  fi
done

echo
if ! read -r -p "Proceed? This writes, runs prepare-release.sh per module and commits on '${branch}'. [y/N] " reply; then
  echo
  echo "Aborted at end of input - nothing changed." >&2
  exit 1
fi
case "${reply}" in
  y | Y) ;;
  *)
    echo "Aborted - nothing changed."
    exit 1
    ;;
esac

# --- prepare each module, committing as the manual procedure instructs --------

# A module whose sibling pins move first gets its upgrade bullets, committed
# on their own since prepare-release.sh refuses a dirty tree. For a module
# released only to carry upgrades they are also the '## Unreleased' section
# that script demands. The commit sits immediately before the module's prepare
# commit and after the prepare commits of every sibling its bullets name.
for module in "${ordered_modules[@]}"; do
  new_version="$(chosen_version "${module}")"
  release_tag="$(release_tag_for "${module}" "${new_version}")"

  bullets="$(upgrade_bullets_for "${module}")"
  if [ -n "${bullets}" ]; then
    changelog="${module}/CHANGELOG.md"
    bullets_file="$(mktemp)"
    printf '%s\n' "${bullets}" > "${bullets_file}"
    # A module with no section of its own gets the heading first, ahead of its
    # newest release heading.
    if [ "$(grep -cx '## Unreleased' "${changelog}")" -eq 0 ]; then
      awk '
        !inserted && /^## / { print "## Unreleased"; print ""; inserted = 1 }
        { print }
      ' "${changelog}" > "${changelog}.tmp"
      mv "${changelog}.tmp" "${changelog}"
    fi
    # The bullets end the section's '### Changed' subsection, which is added at
    # the end of the section when the module's own entries have none. Blank
    # lines are held back until the next line is known, so the bullets follow
    # what precedes them after one blank line and the section keeps one blank
    # line before the heading that follows it. State 0 is before the section,
    # 1 inside it, 2 inside its '### Changed' subsection and 3 after it.
    awk -v bullets_file="${bullets_file}" '
      function bullets(   line) {
        while ((getline line < bullets_file) > 0) print line
        close(bullets_file)
      }
      function flush() {
        while (blanks > 0) { print ""; blanks-- }
      }
      state == 0 { print; if ($0 == "## Unreleased") state = 1; next }
      state == 3 { print; next }
      /^[[:space:]]*$/ { blanks++; next }
      /^## / {
        if (state == 2) { print ""; bullets() } else { flush(); print "### Changed"; print ""; bullets() }
        print ""
        print
        state = 3
        next
      }
      /^### / {
        if (state == 2) { print ""; bullets() }
        flush()
        print
        state = ($0 == "### Changed") ? 2 : 1
        next
      }
      { flush(); print }
      END {
        if (state == 1) { flush(); print "### Changed"; print ""; bullets() }
        if (state == 2) { print ""; bullets() }
      }
    ' "${changelog}" > "${changelog}.tmp"
    mv "${changelog}.tmp" "${changelog}"
    rm -f "${bullets_file}"
    if [ "$(grep -cx '## Unreleased' "${changelog}")" -ne 1 ]; then
      echo "Writing the upgrade section left ${changelog} without exactly one '## Unreleased' heading; inspect the file." >&2
      exit 1
    fi
    git add -- "${changelog}"
    git commit --quiet --message="Add dependency upgrade changelog entries for release ${release_tag}."
    echo "==> committed: Add dependency upgrade changelog entries for release ${release_tag}."
  fi

  pin_arguments=()
  while read -r dependency dependency_current; do
    if in_list "${dependency}" "${release_modules[@]}"; then
      pin_arguments+=("${dependency}=$(chosen_version "${dependency}")")
    else
      pin_arguments+=("${dependency}=${dependency_current}")
    fi
  done < <(sibling_requires_of "${module}")

  echo
  # Suppress prepare-release.sh's next-steps guidance: this script performs
  # those steps itself, immediately below.
  PREPARE_RELEASE_SUPPRESS_NEXT_STEPS=1 \
    ./scripts/prepare-release.sh "${module}" "${new_version}" ${pin_arguments[@]+"${pin_arguments[@]}"}
  git add -- $(prepared_release_paths "${module}")
  git commit --quiet --message="Prepare release ${release_tag}."
  echo "==> committed: Prepare release ${release_tag}."
done

# --- pre-flight, as RELEASING.md's next step ----------------------------------

echo
./scripts/check-release-consistency.sh

echo
echo "✅ Prepared $(printf '%s ' "${ordered_modules[@]}")on '${branch}', one commit per step."
echo
echo "Review the commits, push the branch and open the release PR."
echo "When it merges, the Release workflow pushes the tags in dependency order."
