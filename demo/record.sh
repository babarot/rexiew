#!/usr/bin/env bash
# Record demo.tape with VHS into docs/demo.gif. VHS is the one in PATH, or else
# borrowed from nixpkgs. rexiew runs for real, in a made-up repository and beside
# a stand-in for Rex, see setup.sh.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
# Nothing here may reach the Rex that this may run in.
for name in $(compgen -e | grep '^REX' || true); do unset "$name"; done

vhs=(vhs)
command -v vhs >/dev/null || vhs=(nix run nixpkgs#vhs --)

dir="$(mktemp -d "${TMPDIR:-/tmp}/rexiew-demo.XXXXXX")"
trap 'rm -rf "$dir"' EXIT
"$root/demo/setup.sh" "$dir"

cp "$root/demo/demo.tape" "$dir/demo.tape"
(cd "$dir" && "${vhs[@]}" demo.tape)
grep -q 'pay out' "$dir/rex/pasted" || {
	echo "the review did not get to the agent, so the recording does not show it" >&2
	exit 1
}
cp "$dir/demo.gif" "$root/docs/demo.gif"
ls -lh "$root/docs/demo.gif"
