"""Puts the two recordings into page.html, with the captions and the times of the
camera taken from when things happened in them.

Usage: build.py DIR LOOK REXIEW_SLOW AGENT_SLOW AGENT_FPS, with the folder of record.sh, how
much slower each was recorded, and the frames in a second of that of the agent. film.py
has made a film of rexiew already."""

import json
import os
import shutil
import sys

from film import ENCODE, TOLD, ffmpeg, film, presses

DIR, LOOK = sys.argv[1:3]
REXIEW_SLOW, AGENT_SLOW, AGENT_FPS = (int(n) for n in sys.argv[3:6])
HERE = os.path.dirname(os.path.abspath(__file__))
CLAUDE = 1.22  # when claude was run, in the recording of the agent
rexiew, agent = f"{DIR}/rexiew/rexiew.mp4", f"{DIR}/agent/agent.mp4"


def marks(path):
    with open(path) as f:
        return {name: float(at) for name, at in (line.split() for line in f)}


did = marks(f"{DIR}/agent/marks")
fixing = marks(f"{DIR}/rexiew/rex/marks")


def clip(name):
    """When the agent did something, in its recording."""
    return CLAUDE + (did[name] - did["start"]) / AGENT_SLOW


# rexiew opens once the agent is done, and its recording begins with that. The
# agent is on the screen as narrow as it is then a moment before the mark.
OPEN = round(clip("narrow") - 0.19, 2)


film(DIR, "agent", LOOK, AGENT_SLOW * AGENT_FPS)
seen = {key: [OPEN + at for at in times] for key, times in presses(DIR).items()}
sent = seen["s"][0]
paste = sent + 0.1  # it is in the input of the agent a moment later
t = dict(
    typing=clip("typing"),
    prompt=clip("prompt"),
    open=OPEN,
    jump=seen["]"][0],
    comment=seen["c"][0],
    sent=sent,
    fixed=sent + (fixing["fixed"] - fixing["pasted"]) / REXIEW_SLOW,
    replied=sent + (fixing["replied"] - fixing["pasted"]) / REXIEW_SLOW,
    find=seen["n"][0],
    read=seen["Enter"][1],
    turn=seen["Shift+Tab"][0],
    turned=seen["Shift+Tab"][1],
    end=seen["Shift+Tab"][1] + 3.0,
)
t = {name: round(at, 2) for name, at in t.items()}
edit = paste + clip("step5") - clip("pasted")
reply = paste + clip("step7") - clip("pasted")
print(t, f"and the agent makes its edit at {edit:.2f} and replies at {reply:.2f}")
for what, by_agent, shown in ("fix", edit, t["fixed"]), ("reply", reply, t["replied"]):
    if abs(by_agent - shown) > 0.6:
        sys.exit(f"rexiew does not show the {what} when the agent makes it: change the seconds in ../rex or model.py")


# The agent waits after its answer until the review gets to it, for as long as
# the comment takes.
cut, again = clip("narrow") + 0.8, clip("pasted") - 0.05
ffmpeg(
    "-i",
    agent,
    "-filter_complex",
    f"[0]split[a][b];[a]trim=0:{cut},setpts=PTS-STARTPTS,fps=30,tpad=stop_mode=clone:stop_duration={paste - cut}[x];"
    f"[b]trim=start={again},setpts=PTS-STARTPTS,fps=30,tpad=stop_mode=clone:stop_duration=20[y];"
    f"[x][y]concat,trim=0:{t['end']},{TOLD}",
    *ENCODE,
    f"{DIR}/page/assets/agent.mp4",
)
shutil.copy(rexiew, f"{DIR}/page/assets/rexiew.mp4")


def caption(name, start, end, keys, text):
    pressed = "".join(f"<kbd>{key}</kbd>" for key in keys)
    return (
        f'      <div id="cap-{name}" class="clip caption" data-start="{start:.2f}" data-duration="{end - start:.2f}" '
        f'data-track-index="1"><div class="pill{"" if keys else " plain"}">{pressed}{text}</div></div>'
    )


captions = [
    caption("open", t["open"] - 0.1, t["jump"] - 0.25, ["⇧", "⌘", "R"], "Open rexiew beside the agent"),
    caption("jump", t["jump"] - 0.2, t["comment"] - 0.7, ["]"], "Jump to the next change"),
    caption("comment", t["comment"] - 0.2, t["comment"] + 2.4, ["c"], "Comment on a line"),
    caption("send", sent - 0.4, sent + 1.3, ["s"], "Send it to the agent"),
    caption("reload", t["fixed"] - 0.1, t["replied"] - 0.05, [], "The diff updates by itself"),
    caption("replied", t["replied"] + 0.1, t["find"] - 0.25, [], "The agent replies"),
    caption("reply", t["find"] - 0.2, t["read"] + 2.4, ["n", "⏎"], "Read the reply at the line"),
    caption("turn", t["turn"] - 0.2, t["turned"] + 2.6, ["⇧Tab", "⇧Tab"], "See only the last turn"),
]
with open(f"{HERE}/page.html") as f:
    page = f.read()
for name, value in {
    "LOOK": LOOK,
    "CAPTIONS": "\n".join(captions),
    "TIMES": json.dumps(t),
    "OPEN": f"{OPEN}",
    "LENGTH": f"{t['end'] - OPEN:.2f}",
    "TOTAL": f"{t['end']:.2f}",
}.items():
    page = page.replace("{{" + name + "}}", value)
with open(f"{DIR}/page/index.html", "w") as f:
    f.write(page)
