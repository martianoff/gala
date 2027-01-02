#!/usr/bin/env bash
#
# Fails when a test is checked in that `bazel test //...` does not run:
#
#   - a *_test.go or *_test.gala file that no test target compiles: gazelle does
#     not manage every BUILD file, and a file nobody listed is silently not run;
#   - an examples/**/*.out file that no test target compares;
#   - a test target tagged `manual`, which //... leaves out.
#
# Exceptions, each with its reason, are in tools/ci/tests_not_run.tsv. One that
# no longer matches anything fails too. It needs a Bazel workspace, and builds
# nothing.
#
#   tools/ci/check_tests_run.sh

set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

exceptions=tools/ci/tests_not_run.tsv
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

query() { MSYS_NO_PATHCONV=1 bazel query "$1" --output=label | tr -d '\r' | sort -u; }
# to_path: labels of this repository's files to their paths.
to_path() { sed -n -e 's|^//:||p' -e 's|^//\([^:]*\):|\1/|p'; }

# The files that the tests' rules take as sources, or compare with. Files that
# only a filegroup lists, or a test gets as data, do not count: the corpus
# guards read every example and every transformer test that way.
run='let t = deps(tests(//...)) in let rules = $t except kind(filegroup, $t) in'
query "$run kind('source file', labels(srcs, \$rules) + labels(src, \$rules))" | to_path > "$tmp/compiled"
query 'labels(expected, //examples/...)' | to_path > "$tmp/compared"
query "attr(tags, '\bmanual\b', tests(//...) + kind('_test rule', //...))" > "$tmp/not_run"

git ls-files '*_test.go' '*_test.gala' > "$tmp/tests"
git ls-files 'examples/**.out' > "$tmp/outputs"
for list in compiled compared tests outputs; do
  # An empty list would make the comparison below pass or fail for nothing.
  [[ -s "$tmp/$list" ]] || { echo "::error::the list of $list files is empty" >&2; exit 1; }
done
grep -vxFf "$tmp/compiled" "$tmp/tests" >> "$tmp/not_run" || true
grep -vxFf "$tmp/compared" "$tmp/outputs" >> "$tmp/not_run" || true

echo "checked $(wc -l < "$tmp/tests") test files and $(wc -l < "$tmp/outputs") expected outputs of examples"

# An exception is a path or a label, or a directory and everything below it
# (dir/**), then a tab and the reason.
tr -d '\r' < "$exceptions" | awk -F '\t' -v notrun="$tmp/not_run" -v file="$exceptions" '
  function fail(message) { print "::error::" message; failed = 1 }
  /^#/ || /^$/ { next }
  NF != 2 || $2 ~ /^ *$/ { fail(file ":" NR ": want a path or label, a tab and a reason"); next }
  { entries[++n] = $1 }
  END {
    while ((getline name < notrun) > 0) {
      excused = 0
      for (i = 1; i <= n; i++) {
        entry = entries[i]
        prefix = entry
        if (name == entry || (sub(/\/\*\*$/, "/", prefix) && index(name, prefix) == 1)) { used[i] = excused = 1 }
      }
      if (!excused) fail(name " is not run by bazel test //...: add it to a test target, or to " file " with the reason")
    }
    for (i = 1; i <= n; i++) if (!used[i]) fail(file ": " entries[i] " matches nothing that is not run; remove it")
    exit failed
  }' >&2
