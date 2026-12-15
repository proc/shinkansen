#!/bin/sh
# Bump the version in internal/bot/bot.go (const Version = "X.Y.Z").
#
#   scripts/bump-version.sh            # patch: 1.6.1 -> 1.6.2
#   scripts/bump-version.sh minor      # 1.6.1 -> 1.7.0
#   scripts/bump-version.sh major      # 1.6.1 -> 2.0.0
#   scripts/bump-version.sh 1.8.0      # set it exactly
#   scripts/bump-version.sh -c [...]   # also commit it as "bump version"
set -eu

cd "$(dirname "$0")/.."
file=internal/bot/bot.go

commit=0
if [ "${1:-}" = "-c" ] || [ "${1:-}" = "--commit" ]; then
	commit=1
	shift
fi
what=${1:-patch}

old=$(sed -nE 's/^const Version = "([0-9]+\.[0-9]+\.[0-9]+)"$/\1/p' "$file")
if [ -z "$old" ]; then
	echo "no 'const Version = \"X.Y.Z\"' line found in $file" >&2
	exit 1
fi
IFS=. read -r major minor patch <<EOV
$old
EOV

case $what in
patch) new="$major.$minor.$((patch + 1))" ;;
minor) new="$major.$((minor + 1)).0" ;;
major) new="$((major + 1)).0.0" ;;
*)
	if echo "$what" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
		new=$what
	else
		echo "usage: $0 [-c] [patch|minor|major|X.Y.Z]" >&2
		exit 2
	fi
	;;
esac

tmp=$(mktemp)
sed -E "s/^const Version = \"$old\"$/const Version = \"$new\"/" "$file" >"$tmp"
cat "$tmp" >"$file" # keep the file's mode
rm -f "$tmp"
echo "$old -> $new"

if [ "$commit" = 1 ]; then
	git commit -q -m "bump version" -- "$file"
	echo "committed: $(git log -1 --oneline)"
fi
