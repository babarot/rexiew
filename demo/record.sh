#!/usr/bin/env bash
# Record the tapes with VHS into docs/demo, each on a dark and on a light
# background. VHS is the one in PATH, or else borrowed from nixpkgs. rexiew runs
# for real, in a made-up repository and beside stand-ins for Rex and gh, see
# setup.sh. The review at the top of the README is a video with the agent beside
# it, see video/record.sh.
#
# Usage: record.sh [NAME...], the names of the tapes, or review, or all
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
# Nothing here may reach the Rex that this may run in.
for name in $(compgen -e | grep '^REX' || true); do unset "$name"; done

if vhs="$(command -v vhs)"; then :; else
	vhs="$(nix build --no-link --print-out-paths nixpkgs#vhs | head -1)/bin/vhs"
fi
names=("$@")
if [ $# = 0 ]; then
	for tape in "$root"/demo/tapes/*.tape; do names+=("$(basename "$tape" .tape)"); done
	names+=(review)
fi

all="$(mktemp -d "${TMPDIR:-/tmp}/rexiew-demo.XXXXXX")"
trap 'rm -rf "$all"' EXIT
(cd "$root" && CGO_ENABLED=0 go build -trimpath -o "$all/rexiew" .)
mkdir -p "$root/docs/demo"

# steps reads a tape and has how often to press a key to get from one setting to
# another, written as theme.dark..file_list.position, by the order of the popup. The
# tape waits for the row after it, so a wrong count ends the recording.
steps() {
	local names
	names="$(sed -n '/^func offered/,/^}/p' "$root/internal/tui/settings.go" | grep -o '"[a-z_]*\.[a-z_]*"' | tr -d '"')"
	awk 'FNR == NR { at[$0] = NR; next }
		match($0, /[a-z_]+\.[a-z_]+\.\.[a-z_]+\.[a-z_]+/) {
			split(substr($0, RSTART, RLENGTH), name, /\.\./)
			if (!(name[1] in at) || !(name[2] in at)) { print "no such setting: " $0 >"/dev/stderr"; exit 1 }
			$0 = substr($0, 1, RSTART - 1) (at[name[2]] - at[name[1]]) substr($0, RSTART + RLENGTH)
		} { print }' <(echo "$names") -
}

# record NAME LOOK THEME has a folder of its own, so that several can run.
record() {
	local dir="$all/$1-$2"
	mkdir "$dir"
	"$root/demo/setup.sh" "$dir" "$all/rexiew"
	{
		echo "Output demo.gif"
		echo "Set Theme \"$3\""
		cat "$root/demo/tapes/settings"
		sed -n '/^Set /p' "$root/demo/tapes/$1.tape"
		cat "$root/demo/tapes/begin"
		sed '/^Set /d' "$root/demo/tapes/$1.tape" | steps
		cat "$root/demo/tapes/end"
	} >"$dir/demo.tape"
	if ! (cd "$dir" && "$vhs" demo.tape) >"$dir/log" 2>&1; then
		cat "$dir/log" >&2
		echo "$1 ($2) could not be recorded" >&2
		return 1
	fi
	cp "$dir/demo.gif" "$root/docs/demo/$1-$2.gif"
	ls -lh "$root/docs/demo/$1-$2.gif"
}

# Not more than the two of a tape at once: VHS loses frames when the machine is
# busy, and the recording then runs too fast.
failed=0
for name in "${names[@]}"; do
	if [ "$name" = review ]; then
		"$root/demo/video/record.sh" || failed=1
		continue
	fi
	record "$name" dark "Catppuccin Mocha" &
	dark=$!
	record "$name" light "Catppuccin Latte" &
	wait "$dark" || failed=1
	wait $! || failed=1
done
exit "$failed"
