"""Makes a film of the frames of a recording, and tells when the keys were pressed in
that of rexiew.

Usage: film.py DIR LOOK FPS, which makes that of rexiew and fails when the recording is no
good, with the folder of record.sh and the frames in a second"""

import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
KEY = 0.045  # seconds for a key that is typed in rexiew
GROUNDS = {"dark": "0x1e1e2e", "light": "0xeff1f5"}  # of the themes of record.sh
SIZES = {"rexiew": "2400x1520", "agent": "3524x1520"}

# Lossless, with all of the colors, and told what they are: a browser guesses wrong.
TOLD = "setparams=colorspace=bt709:color_primaries=bt709:color_trc=bt709:range=tv"
COLOR = f"scale=out_color_matrix=bt709:out_range=tv,format=yuv444p,{TOLD}"
ENCODE = ["-c:v", "libx264", "-qp", "0", "-preset", "veryfast", "-g", "15"]


def ffmpeg(*args):
    subprocess.run(["ffmpeg", "-v", "error", "-y", *args], check=True)


def film(folder, name, look, fps):
    """Puts the frames of VHS together, which has the cursor apart from the text."""
    size = SIZES[name]
    frames = f"{folder}/{name}/frames"
    first = min(int(n[11:16]) for n in os.listdir(frames) if n.startswith("frame-text-"))
    of = ["-framerate", str(fps), "-start_number", str(first), "-i"]
    ffmpeg(
        *of,
        f"{frames}/frame-text-%05d.png",
        *of,
        f"{frames}/frame-cursor-%05d.png",
        "-f",
        "lavfi",
        "-i",
        f"color={GROUNDS[look]}:s={size}:r={fps},format=rgb24",
        "-filter_complex",
        f"[0][1]overlay=format=rgb[t];[2][t]overlay=(W-w)/2:(H-h)/2:format=rgb:shortest=1,{COLOR}",
        *ENCODE,
        f"{folder}/{name}/{name}.mp4",
    )


def presses(folder):
    """The keys of the tape, and when the picture changed for each: a recording
    runs a little ahead of the tape, or behind it."""
    out = subprocess.run(
        [
            "ffmpeg",
            "-hide_banner",
            "-i",
            f"{folder}/rexiew/rexiew.mp4",
            "-vf",
            "scale=1200:-1,mpdecimate=hi=300:lo=150:frac=0.0005,showinfo",
            "-f",
            "null",
            "-",
        ],
        capture_output=True,
        text=True,
        check=True,
    ).stderr
    changes = [float(t) for t in re.findall(r"pts_time:([\d.]+)", out)]
    at, keys = 0.0, []
    with open(f"{HERE}/review.tape") as tape:
        for line in tape:
            line = line.strip()
            if m := re.match(r"Sleep ([\d.]+)(ms|s)", line):
                at += float(m[1]) * (1 if m[2] == "s" else 0.001)
            elif m := re.match(r'Type "(.*)"', line):
                keys.append((m[1], at))
                at += KEY * len(m[1])
            elif line in ("Enter", "Shift+Tab"):
                keys.append((line, at))
                at += KEY
    seen, drift = {}, 0.0
    for name, t in keys:
        near = min(changes, key=lambda c: abs(c - t - drift))
        if abs(near - t) > 0.8:
            sys.exit(
                f"nothing changed for {name} at {t:.2f}, the nearest is at {near:.2f}: is the machine busy?"
            )
        drift = near - t
        seen.setdefault(name, []).append(near)
    # The scope changes at once, unless the machine is so busy that rexiew has to
    # tell that it reads.
    first = seen["Shift+Tab"][0]
    if sum(c >= first - 0.01 for c in changes) > len(seen["Shift+Tab"]):
        sys.exit("rexiew had to wait for the changes of a scope: the machine is busy")
    return seen


if __name__ == "__main__":
    film(sys.argv[1], "rexiew", sys.argv[2], int(sys.argv[3]))
    presses(sys.argv[1])
