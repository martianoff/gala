#!/usr/bin/env bash
#
# The formal workflow runs only when a file on its path lists changes. This
# checks that the lists cover every file its Bazel tests are built from, so a
# change to one of them cannot skip the tests. It needs a Bazel workspace, and
# builds nothing.
#
#   tools/ci/check_formal_paths.sh

set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

workflow=.github/workflows/formal.yml
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# The targets of the workflow's `bazel test` commands.
mapfile -t targets < <(tr -d '\r' < "$workflow" | awk '
  /^ *#/ { next }
  /bazel test --config=formal/ { on = 1 }
  on { for (i = 1; i <= NF; i++) if ($i ~ /^\/\//) print $i }
  on && !/\\$/ { on = 0 }' | sort -u)
if (( ${#targets[@]} == 0 )); then
  echo "::error::found no 'bazel test --config=formal' targets in $workflow" >&2
  exit 1
fi

# paths_of <event>: the workflow's path list for the event.
paths_of() {
  tr -d '\r' < "$workflow" | awk -v event="$1" '
    /^[^ #]/ { on = ($0 == "on:"); list = 0 }
    on && /^  [a-z_]+:/ { current = $1; list = 0; next }
    on && current == event ":" && /^    [a-z-]+:/ { list = ($1 == "paths:"); next }
    list && /^      - / { sub(/^      - /, ""); gsub(/\047/, ""); print }' | sort
}
paths_of pull_request > "$tmp/pull_request"
paths_of push > "$tmp/push"
if [[ ! -s "$tmp/pull_request" ]]; then
  echo "::error::found no pull_request paths in $workflow" >&2
  exit 1
fi
if ! diff "$tmp/pull_request" "$tmp/push"; then
  echo "::error::the pull_request and push path lists of $workflow differ" >&2
  exit 1
fi

# Every source file the targets reach, and the BUILD and .bzl files that
# define them; labels of other repositories start with @.
expression="let t = deps($(IFS=+; echo "${targets[*]}")) in kind('source file', \$t) + buildfiles(\$t)"
MSYS_NO_PATHCONV=1 bazel query "$expression" --output=label > "$tmp/labels"
{
  tr -d '\r' < "$tmp/labels" | sed -n -e 's|^//:||p' -e 's|^//\([^:]*\):|\1/|p'
  # What Bazel resolves the other repositories from, which no query shows.
  printf '%s\n' MODULE.bazel MODULE.bazel.lock go.mod go.sum
} | sort -u > "$tmp/files"

# A path is a file, or a directory and everything below it (dir/**).
awk '
  FNR == NR { if (sub(/\/\*\*$/, "/")) dirs[$0]; else files[$0]; next }
  $0 in files { next }
  { for (d in dirs) if (index($0, d) == 1) next; print }' "$tmp/pull_request" "$tmp/files" > "$tmp/uncovered"

echo "${#targets[@]} targets are built from $(wc -l < "$tmp/files") files of this repository"
if [[ -s "$tmp/uncovered" ]]; then
  echo "::error::$workflow does not run when these files change, although its tests are built from them; add them to both path lists:" >&2
  cat "$tmp/uncovered" >&2
  exit 1
fi
