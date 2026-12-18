#!/usr/bin/env bash
# Usage: scripts/update-advisories.sh
# Rebuilds internal/analyze/security/dependencies/advisories.csv from the Go vulnerability database
# (https://vuln.go.dev). The first line records the database's modification date, which
# `devex analyze security dependencies` reports. Needs curl, unzip, and jq.
set -eu

out="internal/analyze/security/dependencies/advisories.csv"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

curl -fsSL -o "$tmp/vulndb.zip" https://vuln.go.dev/vulndb.zip
unzip -q "$tmp/vulndb.zip" -d "$tmp/db"
date=$(jq -r '.modified[:10]' "$tmp/db/index/db.json")

# One row per affected version range of a module: introduced is empty from the first version, fixed is
# empty while no fix exists. The standard library and toolchain are skipped: go.mod does not pin them.
cat >"$tmp/rows.jq" <<'JQ'
select(.withdrawn == null)
| .id as $id | (.summary // "" | gsub("[\r\n]+"; " ") | .[:140]) as $sum
| .affected[]? | select(.package.ecosystem == "Go" and .package.name != "stdlib" and .package.name != "toolchain")
| .package.name as $mod
| .ranges[]? | select(.type == "SEMVER")
| (reduce .events[] as $e ({rows: [], intro: "", open: false};
    if $e.introduced != null then .intro = (if $e.introduced == "0" then "" else $e.introduced end) | .open = true
    elif $e.fixed != null then .rows += [[.intro, $e.fixed]] | .intro = "" | .open = false
    else . end)) as $r
| ($r.rows + (if $r.open then [[$r.intro, ""]] else [] end))[]
| [$mod, .[0], .[1], $id, $sum] | @csv
JQ
{
  echo "# Go vulnerability database (https://vuln.go.dev), data date: $date"
  echo "module,introduced,fixed,id,summary"
  jq -r -f "$tmp/rows.jq" "$tmp"/db/ID/*.json | LC_ALL=C sort -u
} >"$out"
echo "Wrote $out (data date $date)"
