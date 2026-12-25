# Prints the CHANGELOG.md entry for one version as GitHub release notes, run by .github/workflows/cd.yml:
#   awk -v version=X.Y.Z -f scripts/release-notes.awk CHANGELOG.md CHANGELOG.md
# Same text as mindsers/changelog-reader-action v2.4.0 (1faaf50): link definition lines are dropped from the
# entry and the definitions of its `[name][]` references are appended. Fails on a missing or empty entry.
# Tested by b2/release_notes_test.go.

function add_link(line) {
  if (line ~ /^\[[^]]+\]:[[:space:]]?(https?:\/\/)?[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)+[^ \t]+$/ && line ~ /^\[[^]]+\]:[ \t]*http/) links[tolower(substr(line, 2, index(line, "]:") - 2))] = line
}
FNR == NR {
  add_link($0)
  if ($0 ~ /[^[:space:]]/) last = $0
  next
}
# The action trims the whole file before reading definitions, so the last non-blank line may end in spaces.
!trimmed { trimmed = 1; sub(/[[:space:]]+$/, "", last); add_link(last) }
/^## / && !done {
  if (found) { done = 1; next }
  split(substr($0, 4), parts, " - ")
  if (match(parts[1], /[A-Za-z0-9.+-]+/) && substr(parts[1], RSTART, RLENGTH) == version) { found = 1; next }
}
found && !done { raw = raw (n++ ? "\n" : "") $0 }
END {
  if (!found) { print "No log entry found for version " version > "/dev/stderr"; exit 1 }
  sub(/[ \t\r\n]+$/, "", raw)
  count = split(raw, lines, "\n"); body = ""; m = 0
  for (i = 1; i <= count; i++) if (lines[i] !~ /^\[.*\]:[ \t]*http/) body = body (m++ ? "\n" : "") lines[i]
  if (body !~ /[^ \t\r\n]/) { print "Log entry for version " version " is empty" > "/dev/stderr"; exit 1 }
  rest = body; refs = ""
  while (match(rest, /\[[^]]+\]\[\]/)) {
    k = tolower(substr(rest, RSTART + 1, RLENGTH - 4)); rest = substr(rest, RSTART + RLENGTH)
    if (!(k in seen)) { seen[k] = 1; if (k in links) refs = refs "\n" links[k] }
  }
  printf "%s%s", body, refs
}
