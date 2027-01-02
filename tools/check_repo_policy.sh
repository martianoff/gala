#!/usr/bin/env bash
#
# Mechanical checks for the rules in AGENTS.md that a reviewer — human or
# agent — should never have to catch by eye. CI runs this on every pull
# request; run it locally before pushing.
#
#   tools/check_repo_policy.sh                 # check the working tree
#   tools/check_repo_policy.sh origin/master   # ... and commit messages in origin/master..HEAD
#
# PR_TITLE and PR_BODY, when set, are checked too: master squash-merges, so the
# PR title and description become the commit message that lands. PR_BODY also
# carries the AI-disclosure boxes (section 4), with PR_AUTHOR_ASSOCIATION.

set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

base="${1:-}"
failed=0

fail() {
  echo "::error::$*" >&2
  failed=1
}

# --- 1. generated parser (AGENTS.md rule 1) ---------------------------------
# .gitignore already ignores these; this catches a `git add -f`.
generated="$(git ls-files 'internal/parser/grammar/*.go' 'internal/parser/grammar/*.java' 'internal/parser/native/*.go')"
if [[ -n "$generated" ]]; then
  fail "generated parser sources are committed; edit internal/parser/grammar/gala.g4 instead and remove:"
  echo "$generated" >&2
fi

# --- 2. internal ticket IDs (AGENTS.md rule 7) ------------------------------
# An uppercase tracker key, a dash, a number. Docs that explain the rule write
# the shape as KEY-<n>, which this does not match, so nothing is excluded.
ticket_re='(^|[^A-Za-z0-9_])(FIX|BUG|INC|JIRA|TICKET|ISSUE)-[0-9]+'

if hits="$(git grep -nIE "$ticket_re")"; then
  fail "internal ticket IDs found in files; describe the problem on its own terms:"
  echo "$hits" >&2
fi

if [[ -n "$base" ]]; then
  # One pass over every message; each line is prefixed with its commit so a hit
  # names the commit to reword.
  if hits="$(git log --no-merges --format='@@commit %h%n%B' "$base..HEAD" \
      | awk '/^@@commit / { sha = $2; next } { print sha ": " $0 }' \
      | grep -E "$ticket_re")"; then
    fail "commit messages reference internal ticket IDs; reword them before merging:"
    echo "$hits" >&2
  fi
fi

if hits="$(printf '%s\n%s\n' "${PR_TITLE:-}" "${PR_BODY:-}" | grep -nE "$ticket_re")"; then
  fail "the PR title or description references internal ticket IDs; edit the PR:"
  echo "$hits" >&2
fi

# --- 3. agent files point at AGENTS.md --------------------------------------
# file -> line it must contain
declare -A pointers=(
  [CLAUDE.MD]='@AGENTS.md'
  [GEMINI.md]='@AGENTS.md'
  [.github/copilot-instructions.md]='All agent instructions for this repository live in [AGENTS.md](../AGENTS.md) at the'
)
for f in "${!pointers[@]}"; do
  tr -d '\r' < "$f" 2>/dev/null | grep -qxF "${pointers[$f]}" \
    || fail "$f must keep pointing at AGENTS.md (missing line: ${pointers[$f]})"
done

# --- 4. AI disclosure (CONTRIBUTING.MD#ai-assisted-contributions) ----------
# Only in CI, where PR_BODY is set. The description must keep the template's
# AI Assistance section with exactly one of its two boxes ticked. An
# AI-assisted PR must also tick both sub-boxes; the "I have read and
# understood the whole diff" box is waived for maintainers (OWNER/MEMBER, from
# PR_AUTHOR_ASSOCIATION), whose merge is the accountability.
if [[ -n "${PR_BODY+set}" ]]; then
  ai_section="$(printf '%s\n' "$PR_BODY" | tr -d '\r' \
    | awk '/^##[[:space:]]+AI Assistance[[:space:]]*$/ { on = 1; next } on && /^##[[:space:]]/ { exit } on')"
  ticked() { grep -qiE "^[[:space:]]*[-*][[:space:]]+\[x\][[:space:]]+$1" <<<"$ai_section"; }

  if [[ -z "$ai_section" ]]; then
    fail "the PR description is missing the 'AI Assistance' section from .github/PULL_REQUEST_TEMPLATE.md; restore it and tick one box"
  else
    no_ai=0 ai=0
    ticked 'No AI assistance' && no_ai=1
    ticked 'AI-assisted' && ai=1
    if (( no_ai + ai != 1 )); then
      fail "tick exactly one of 'No AI assistance' / 'AI-assisted' in the PR description's AI Assistance section"
    elif (( ai )); then
      ticked 'The agent followed' \
        || fail "AI-assisted PR: tick 'The agent followed AGENTS.md, and commits it wrote carry a Co-Authored-By: trailer'"
      case "${PR_AUTHOR_ASSOCIATION:-}" in
        OWNER | MEMBER) ;;
        *)
          ticked 'I have read and understood' \
            || fail "AI-assisted PR: a human must tick 'I have read and understood the whole diff' (CONTRIBUTING.MD#ai-assisted-contributions)"
          ;;
      esac
    fi
  fi
fi

# --- 5. one galop version ----------------------------------------------------
# Bazel gets galop from rules_gala's extension, nix downloads the same release;
# their versions must not drift apart.
bazel_galop="$(sed -nE 's/^galop\.toolchain\(version = "([^"]+)"\)/\1/p' MODULE.bazel)"
nix_galop="$(sed -nE 's/^ *galopVersion = "([^"]+)";/\1/p' nix/gala.nix)"
if [[ -z "$bazel_galop" || "$bazel_galop" != "$nix_galop" ]]; then
  fail "galop versions differ: MODULE.bazel galop.toolchain '$bazel_galop', nix/gala.nix galopVersion '$nix_galop'"
fi

# --- 6. one Lean version ----------------------------------------------------
# rules_lean (Bazel, --config=formal) and elan/Lake build formal/; they must
# use the same Lean (formal/README.md).
bazel_lean="$(sed -nE 's/^lean\.toolchain\(version = "([^"]+)"\)/\1/p' MODULE.bazel)"
lake_lean="$(sed -nE 's|^leanprover/lean4:v([^[:space:]]+)|\1|p' formal/lean-toolchain)"
if [[ -z "$bazel_lean" || "$bazel_lean" != "$lake_lean" ]]; then
  fail "Lean versions differ: MODULE.bazel lean.toolchain '$bazel_lean', formal/lean-toolchain '$lake_lean'"
fi

# The theorems COVERAGE.md calls proved are listed twice: for Lake in
# formal/scripts/ProofCheck.lean, for Bazel in formal/BUILD.bazel.
# Every line between the brackets is one name; anything else is kept as is, so
# a line in a shape this parse does not know makes the lists differ.
lake_theorems="$(sed -n '/^def requiredTheorems/,/^\]/p' formal/scripts/ProofCheck.lean \
  | sed -e '1d;$d' -E -e 's/^ *`(.*[^,]),?$/\1/' | sort)"
bazel_theorems="$(sed -n '/^REQUIRED_THEOREMS = \[/,/^\]/p' formal/BUILD.bazel \
  | sed -e '1d;$d' -E -e 's/^ *"(.*)",$/\1/' | sort)"
if [[ -z "$lake_theorems" || "$lake_theorems" != "$bazel_theorems" ]]; then
  fail "required theorems differ between formal/scripts/ProofCheck.lean (requiredTheorems) and formal/BUILD.bazel (REQUIRED_THEOREMS):"
  diff <(echo "$lake_theorems") <(echo "$bazel_theorems") >&2 || true
fi

# Each required theorem's statement is restated in formal/Gala/Statements.lean, as a
# theorem whose whole proof is the original (the line after a `:=`), so a changed
# statement shows in review.
statements=formal/Gala/Statements.lean
if grep -qwE 'sorry|admit' "$statements"; then
  fail "$statements must not use sorry or admit"
fi
while IFS= read -r thm; do
  [[ -z "$thm" ]] && continue
  if ! awk -v t="  $thm" 'prev ~ /:=$/ && $0 == t {found = 1} {prev = $0} END {exit !found}' "$statements"; then
    fail "required theorem $thm has no pinned statement in $statements"
  fi
done <<< "$lake_theorems"

# --- 7. one Go release for GoCore's gc model --------------------------------
# GoCore models the gc toolchain's choices of one Go release
# (formal/Gala/GoCore/GcRuntime.lean); the differential run compares it with
# go run of the Go SDK MODULE.bazel pins, which the formal workflow installs.
bazel_go="$(sed -nE 's/^go_sdk\.download\(version = "([^"]+)"\)/\1/p' MODULE.bazel)"
gocore_go="$(sed -nE 's/^def goVersion : String := "go([^"]+)"/\1/p' formal/Gala/GoCore/GcRuntime.lean)"
difftest_go="$(sed -nE 's/^const GcRuntimeGoVersion = "go([^"]+)"/\1/p' internal/formal/difftest/gocore.go)"
ci_go="$(sed -nE "s/^ *go-version: '([^']+)' # GoCore's gc model/\1/p" .github/workflows/formal.yml)"
if [[ -z "$bazel_go" || "$bazel_go" != "$gocore_go" || "$bazel_go" != "$difftest_go" || "$bazel_go" != "$ci_go" ]]; then
  fail "Go releases differ: MODULE.bazel go_sdk '$bazel_go', GcRuntime.lean goVersion '$gocore_go', difftest GcRuntimeGoVersion '$difftest_go', formal.yml difftest go-version '$ci_go'"
fi

# --- 8. one oldest supported Go ----------------------------------------------
# stdlib.GoVersion is the oldest Go GALA supports and the go line of every
# go.mod it generates; the installers and the Scoop manifest ask for the same Go.
min_go="$(sed -nE 's/^const GoVersion = "([^"]+)"/\1/p' internal/stdlib/stdlib.go)"
sh_go="$(sed -nE 's/^go_min_(major|minor)=([0-9]+)\r?$/\2/p' tools/install/install.sh | paste -sd. -)"
ps_go="$(sed -nE "s/^[\$]goMin = \[version\]'([0-9]+\.[0-9]+)'.*/\1/p" tools/install/install.ps1)"
scoop_go="$(sed -nE 's/.*through Go ([0-9]+\.[0-9]+)\+.*/\1/p' tools/install/render_packaging.sh)"
if [[ -z "$min_go" || "$min_go" != "$sh_go" || "$min_go" != "$ps_go" || "$min_go" != "$scoop_go" ]]; then
  fail "oldest supported Go differs: stdlib.GoVersion '$min_go', install.sh '$sh_go', install.ps1 '$ps_go', render_packaging.sh '$scoop_go'"
fi

# A plain `bazel build //...` must never download Lean (AGENTS.md rule 4).
# formal/lean.bzl gates every Lean rule behind --config=formal, so the rules
# are loaded from there and nowhere else.
if hits="$(git grep -nE '@rules_lean//lean:defs\.bzl' -- '*.bazel' '*.bzl' ':!formal/lean.bzl')"; then
  fail "Lean rules loaded from @rules_lean directly; load them from //formal:lean.bzl so they stay behind --config=formal:"
  echo "$hits" >&2
fi

# --- 9. no Bazel packages in the regression corpus ---------------------------
# A BUILD file would take its directory out of the glob that feeds
# //regression:regression_test, and its programs would silently not run.
if hits="$(git ls-files 'regression/testdata/**/BUILD' 'regression/testdata/**/BUILD.bazel' | grep .)"; then
  fail "BUILD files in regression/testdata; the corpus takes none (regression/README.md):"
  echo "$hits" >&2
fi

if (( failed )); then
  echo "Repo policy check FAILED." >&2
  exit 1
fi
echo "Repo policy check passed."
