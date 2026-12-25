#!/usr/bin/env bash
# Make docs/demo/review-dark.webp and review-light.webp, the video at the top of the
# README: the coding agent and rexiew side by side, from the prompt to the fix that a
# review led to.
#
# Both are recorded with VHS while they run for real. rexiew runs in the made-up
# repository of ../setup.sh. The agent is the Claude Code of this machine, with a
# config folder of its own, and model.py on localhost answers it in place of a
# model, so that it always does the same and nothing leaves the machine. It is
# given what rexiew pasted, and its reply goes to the comment in the recording of
# rexiew, where the stand-in for Rex has given the same one before. build.py then puts
# the recordings into page.html, at the times that were taken down meanwhile, and
# HyperFrames makes a video of it.
#
# Nothing is lossy on the way there, and webp.py is only where it does not show:
# text that is compressed as a film is gets rough edges.
#
# It takes some minutes. Needed are claude, go, node, python3, jq, vhs and ffmpeg.
#
# Usage: record.sh [dark|light [DIR]], both when none is named, and a folder to leave
# everything in, to look into it
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd -P)"
root="$(cd "$here/../.." && pwd -P)"
case "${1-}" in
"")
	"$0" dark
	exec "$0" light
	;;
dark) theme="Catppuccin Mocha" ;;
light) theme="Catppuccin Latte" ;;
*)
	echo "$1 is neither dark nor light" >&2
	exit 1
	;;
esac
look=$1
keep=${2-}
hyperframes=hyperframes@0.10.68
fps=20 # of the video
gsap=gsap@3.15.0

# VHS loses frames of a picture this large, so both are recorded slower, and
# played faster.
rexiew_slow=3
rexiew_fps=8
agent_slow=4
agent_fps=6

# Nothing here may reach the Rex or the account that this may run in.
for name in $(compgen -e | grep -E '^(REX|CLAUDE|ANTHROPIC)' || true); do unset "$name"; done
export HYPERFRAMES_NO_TELEMETRY=1 DO_NOT_TRACK=1 PYTHONDONTWRITEBYTECODE=1

for tool in go npx npm python3 jq vhs ffmpeg ffprobe timeout; do
	command -v "$tool" >/dev/null || { echo "$tool is needed for the video" >&2; exit 1; }
done
# A shim of mise does not work without the home it is of.
claude="$(type -ap claude | grep -v '/mise/shims/' | head -1 || true)"
[ -n "$claude" ] || { echo "claude is needed for the video" >&2; exit 1; }

if [ -n "$keep" ]; then
	mkdir -p "$keep"
	all="$(cd "$keep" && pwd -P)"
	[ -z "$(ls -A "$all")" ] || { echo "$all is not empty" >&2; exit 1; }
else
	all="$(cd "$(mktemp -d "${TMPDIR:-/tmp}/rexiew-video.XXXXXX")" && pwd -P)"
	trap 'chmod -R u+w "$all"; rm -rf "$all"' EXIT
fi
mkdir "$all/rexiew" "$all/agent" "$all/page"
if ! command -v cwebp >/dev/null || ! command -v webpmux >/dev/null; then
	# The link keeps Nix from collecting it before it is used, at the very end.
	nix build --out-link "$all/libwebp" nixpkgs#libwebp
	PATH="$all/libwebp/bin:$PATH"
fi

# tape NAME runs the tape of that name in its folder.
tape() {
	if ! (cd "$all/$1" && timeout 400 vhs "$1.tape") >"$all/$1/log" 2>&1; then
		cat "$all/$1/log" >&2
		echo "$1 could not be recorded" >&2
		exit 1
	fi
}

# times SECONDS SLOW is a sleep of the tape as it is recorded.
times() { awk -v s="$1" -v by="$2" 'BEGIN { printf "%dms", s * by * 1000 }'; }

echo "recording rexiew ($look)"
(cd "$root" && CGO_ENABLED=0 go build -trimpath -o "$all/rexiew.bin" .)
rexiew() {
"$root/demo/setup.sh" "$all/rexiew" "$all/rexiew.bin"
{
	cat <<TAPE
Output frames/
Set Theme "$theme"
Set Shell "bash"
Set FontSize 32
Set Width 2400
Set Height 1520
Set Padding 24
Set Framerate $rexiew_fps
Set PlaybackSpeed $rexiew_slow
Set TypingSpeed $(times 0.045 $rexiew_slow)
Set WaitTimeout 20s
TAPE
	cat "$root/demo/tapes/begin"
	awk -v by="$rexiew_slow" '$1 == "Sleep" {
		s = $2 ~ /ms$/ ? $2 / 1000 : $2 + 0
		printf "Sleep %dms\n", s * by * 1000; next } { print }' "$here/review.tape"
	cat "$root/demo/tapes/end"
} >"$all/rexiew/rexiew.tape"
tape rexiew
if ! grep -q 'pay out' "$all/rexiew/rex/pasted"; then
	echo "the review did not get to the agent, so the video would not show it" >&2
	exit 1
fi
if ! grep -q '^replied ' "$all/rexiew/rex/marks"; then
	cat "$all/rexiew/rex/replied" >&2 || true
	echo "the reply was not saved, so the video would not show it" >&2
	exit 1
fi
}
# rexiew has to tell that it reads when the machine is busy, and sooner or later it is
# not.
for try in {1..10}; do
	rm -rf "$all/rexiew"
	mkdir "$all/rexiew"
	rexiew
	if python3 "$here/film.py" "$all" "$look" $((rexiew_slow * rexiew_fps)); then break; fi
	[ "$try" != 10 ] || exit 1
	echo "recording rexiew again"
done

echo "recording the agent"
box="$all/agent"
mkdir -p "$box/config" "$box/bin" "$box/tmp"
# The repository as it was before the agent began. It has a module here, so that
# the tests of the agent run.
git clone -q -b shipping "$all/rexiew/shop" "$box/shop"
printf 'module shop\n\ngo 1.24\n' >"$box/shop/go.mod"
export GOCACHE="$all/gocache" GOPATH="$all/gopath" GOTOOLCHAIN=local
(cd "$box/shop" && go test ./... >/dev/null) # what comes after it takes no time
jq -r .event.payload.text "$all/rexiew/rex/pasted" |
	sed 's|^Worktree: .*|Worktree: /home/dev/shop|' | perl -pe 'chomp if eof' >"$box/review.txt"

python3 "$here/model.py" "$box" "$agent_slow" &
model=$!
stop() { kill "$model" 2>/dev/null || true; }
if [ -n "$keep" ]; then trap stop EXIT; else trap 'stop; chmod -R u+w "$all"; rm -rf "$all"' EXIT; fi
for _ in $(seq 50); do [ -s "$box/port" ] && break; sleep 0.1; done

key=sk-ant-api03-not-a-real-key-for-a-recording-only
jq -n --arg look "$look" --arg shop "$box/shop" --arg key "${key: -20}" '{
	hasCompletedOnboarding: true, lastOnboardingVersion: "99.0.0", numStartups: 50,
	theme: $look, diffSidebarOpen: false,
	customApiKeyResponses: {approved: [$key], rejected: []},
	projects: {($shop): {hasTrustDialogAccepted: true, hasCompletedProjectOnboarding: true,
		exampleFiles: ["cart.go"], exampleFilesGeneratedAt: (now * 1000 | floor)}}
}' >"$box/config/.claude.json"
echo '{"tui": "fullscreen", "spinnerTipsEnabled": false, "showTurnDuration": false}' >"$box/config/settings.json"
cat >"$box/bin/claude" <<EOF2
#!/bin/sh
exec python3 '$here/drive.py' '$box' $agent_slow '$claude' --permission-mode auto --allowedTools 'Bash(go test:*)' 'Bash(rexiew reply:*)'
EOF2
# The comment to reply to is in the folder of rexiew, and not in that of the agent.
cat >"$box/bin/rexiew" <<EOF2
#!/bin/sh
cd '$all/rexiew/shop' && HOME='$all/rexiew/home' REX_BLOCK=agent '$all/rexiew.bin' "\$@" && touch '$box/replied'
EOF2
cat >"$box/start" <<EOF2
#!/bin/sh
cd '$box/shop' && exec env -i HOME='$box' TMPDIR='$box/tmp' USER=dev SHELL=/bin/bash \\
	PATH='$box/bin:$(dirname "$(command -v go)"):$(dirname "$(command -v python3)"):/usr/bin:/bin' \\
	GOCACHE='$GOCACHE' GOPATH='$GOPATH' GOTOOLCHAIN=local CLAUDE_CONFIG_DIR='$box/config' \\
	ANTHROPIC_API_KEY=$key ANTHROPIC_BASE_URL=http://127.0.0.1:$(cat "$box/port") \\
	CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 DISABLE_AUTOUPDATER=1 \\
	TERM=xterm-256color COLORTERM=truecolor LANG=en_US.UTF-8 PS1='\\W \\$ ' /bin/bash --noprofile --norc
EOF2
chmod +x "$box/bin/claude" "$box/bin/rexiew" "$box/start"
# At this size and with no space between them the letters are as wide as whole
# pixels. Else the black behind the mascot shows as a line above each eye.
cat >"$box/agent.tape" <<TAPE
Output frames/
Set Theme "$theme"
Set Shell "bash"
Set FontSize 30
Set LetterSpacing 0
Set Width 3524
Set Height 1520
Set Padding 24
Set Framerate $agent_fps
Set PlaybackSpeed $agent_slow
Set TypingSpeed $(times 0.07 $agent_slow)
Hide
Type "exec ./start"
Enter
Sleep 1s
Type "clear"
Enter
Sleep 500ms
Show
Sleep $(times 0.5 $agent_slow)
Type "claude"
Sleep $(times 0.3 $agent_slow)
Enter
Sleep $(times 23 $agent_slow)
Hide
TAPE
tape agent
stop
if ! grep -q '^end ' "$box/marks"; then
	echo "the agent did not get to the end of what it is to do" >&2
	exit 1
fi
if [ ! -e "$box/replied" ]; then
	echo "the reply of the agent was not saved, and the video would show that" >&2
	exit 1
fi

echo "making the video"
mkdir "$all/page/assets" "$all/gsap"
(cd "$all/gsap" && npm pack --silent "$gsap" >/dev/null && tar -xzf ./*.tgz)
cp "$all/gsap/package/dist/gsap.min.js" "$all/page/assets/"
echo '{"name": "review", "private": true, "type": "module"}' >"$all/page/package.json"
echo '{"id": "review", "name": "review"}' >"$all/page/meta.json"
echo '{"paths": {"assets": "assets"}}' >"$all/page/hyperframes.json"
python3 "$here/build.py" "$all" "$look" "$rexiew_slow" "$agent_slow" "$agent_fps"
(
	cd "$all/page"
	for what in "check" "render --format png-sequence --video-frame-format png --resolution 1440p --fps $fps -o frames"; do
		# shellcheck disable=SC2086 # they are several words
		npx -y "$hyperframes" $what >"${what%% *}.log" 2>&1 || { cat "${what%% *}.log" >&2; exit 1; }
	done
)
python3 "$here/webp.py" "$all/page/frames" "$fps" "$all/review.webp"
cp "$all/review.webp" "$root/docs/demo/review-$look.webp"
ls -lh "$root/docs/demo/review-$look.webp"
