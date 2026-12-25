"""Makes an animated WebP of PNG frames. What stands still is as good as lossless,
since text gets rough edges otherwise, and has only the tiles that changed. While
all of the picture moves it is lossy: nobody sees it there, and it would be large.

Usage: webp.py DIR FPS OUT, with cwebp and webpmux in PATH"""

import concurrent.futures
import glob
import os
import subprocess
import sys

DIR, FPS, OUT = sys.argv[1], int(sys.argv[2]), sys.argv[3]
SMALL = ["-lossless", "-q", "90"]
SHARP = ["-near_lossless", "40", "-q", "90"]
MOVING = ["-q", "25", "-sharp_yuv"]
PART = 0.1  # up to how much of it a change is a small one
LARGE = 0.15  # how much of the picture has to change for it to be a move

names = sorted(glob.glob(f"{DIR}/*.png"))
size = subprocess.check_output(
    ["ffprobe", "-v", "error", "-show_entries", "stream=width,height", "-of", "csv=p=0", names[0]], text=True
)
W, H = (int(n) for n in size.strip().split(","))
TILE = 16
STEP = TILE * 3  # in bytes of a line
COLUMNS, ROWS = -(-W // TILE), -(-H // TILE)


def frames():
    args = ["ffmpeg", "-v", "error", "-f", "concat", "-safe", "0", "-i", f"{DIR}/list.txt"]
    with open(f"{DIR}/list.txt", "w") as f:
        f.writelines(f"file '{name}'\nduration {1 / FPS}\n" for name in names)
    args += ["-fps_mode", "passthrough", "-f", "rawvideo", "-pix_fmt", "rgb24", "-"]
    with subprocess.Popen(args, stdout=subprocess.PIPE) as p:
        while len(frame := p.stdout.read(W * H * 3)) == W * H * 3:
            yield frame


def changed(was, now):
    """The tiles that are not the same, each as its column and its row."""
    if was is None:
        return {(x, y) for y in range(ROWS) for x in range(COLUMNS)}
    tiles = set()
    for line in range(H):
        a, b = was[line * W * 3 : (line + 1) * W * 3], now[line * W * 3 : (line + 1) * W * 3]
        if a != b:
            y = line // TILE
            tiles.update(
                (x, y) for x in range(COLUMNS) if a[x * STEP : (x + 1) * STEP] != b[x * STEP : (x + 1) * STEP]
            )
    return tiles


def noise(was, now, tile):
    """The browser does not always draw the edge of a letter the same. Nobody sees
    that, but it would be most of the file. A shadow that fades changes all of a tile."""
    x, y = tile
    total = 0
    for line in range(y * TILE, min((y + 1) * TILE, H)):
        at = line * W * 3 + x * STEP
        end = min(at + STEP, (line + 1) * W * 3)
        off = [abs(a - b) for a, b in zip(was[at:end], now[at:end])]
        if max(off) > 12:
            return False
        total += sum(off)
    return total < TILE * STEP / 2


def without(tiles, was, now):
    """The frame as it is on the screen when these tiles are left as they were."""
    out = bytearray(now)
    for x, y in tiles:
        for line in range(y * TILE, min((y + 1) * TILE, H)):
            at = line * W * 3 + x * STEP
            end = min(at + STEP, (line + 1) * W * 3)
            out[at:end] = was[at:end]
    return bytes(out)


def whole(tiles):
    """All tiles of the box around these."""
    columns, rows = [x for x, _ in tiles], [y for _, y in tiles]
    return {(x, y) for x in range(min(columns), max(columns) + 1) for y in range(min(rows), max(rows) + 1)}


def picture(frame, tiles):
    """The box around the tiles, as a PAM that is transparent everywhere else."""
    left, right = min(x for x, _ in tiles), max(x for x, _ in tiles) + 1
    top, bottom = min(y for _, y in tiles), max(y for _, y in tiles) + 1
    x0, y0, x1, y1 = left * TILE, top * TILE, min(right * TILE, W), min(bottom * TILE, H)
    head = f"P7\nWIDTH {x1 - x0}\nHEIGHT {y1 - y0}\nDEPTH 4\nMAXVAL 255\nTUPLTYPE RGB_ALPHA\nENDHDR\n"
    out = bytearray((x1 - x0) * (y1 - y0) * 4)
    for line in range(y0, y1):
        for x in range(left, right):
            if (x, line // TILE) in tiles:
                n = min(TILE, W - x * TILE)
                a, b = (line * W + x * TILE) * 3, ((line - y0) * (x1 - x0) + x * TILE - x0) * 4
                for c in range(3):
                    out[b + c : b + n * 4 : 4] = frame[a + c : a + n * 3 : 3]
                out[b + 3 : b + n * 4 : 4] = b"\xff" * n
    return head.encode() + out, x0, y0


def encode(job):
    i, now, tiles, lossy = job
    out = f"{DIR}/{i:05d}.webp"
    pam, x, y = picture(now, tiles)
    # What is nearly lossless differs a little from what is around it, which shows as
    # an edge around a letter that is typed.
    how = MOVING if lossy else SMALL if len(tiles) < PART * COLUMNS * ROWS else SHARP
    subprocess.run(["cwebp", "-quiet", *how, "-m", "5", "-o", out, "--", "-"], input=pam, check=True)
    return i, out, x, y, lossy


def shots():
    """What to draw when: the frame, its tiles, and whether it may be lossy."""
    was, rough, held = None, set(), None
    for i, now in enumerate(frames()):
        tiles = changed(was, now)
        if len(tiles) <= LARGE * COLUMNS * ROWS:
            same = {tile for tile in tiles if noise(was, now, tile)}
            tiles -= same
            now = without(same, was, now) if same else now
        was = now
        if not tiles:
            continue
        if held:  # it is known now how long the one before stays
            j, frame, of, moves = held
            lossy = moves and i == j + 1
            of = of | rough
            if lossy:  # what is transparent would show as dark lines around the tiles
                of = whole(of)
            yield j, frame, of, lossy
            rough = of if lossy else set()  # it is drawn again as soon as it can be sharp
        held = i, now, tiles, len(tiles) > LARGE * COLUMNS * ROWS
    # The last one stays until the loop begins again, so it is always sharp.
    yield held[0], held[1], held[2] | rough, False


def main():
    # The frames are too large to have all of them at once.
    done, waiting = [], []
    with concurrent.futures.ProcessPoolExecutor(max(1, (os.cpu_count() or 2) // 2)) as pool:
        for job in shots():
            waiting.append(pool.submit(encode, job))
            if len(waiting) > 16:
                done.append(waiting.pop(0).result())
        done += [w.result() for w in waiting]

    args = []
    for k, (i, file, x, y, _) in enumerate(done):
        until = done[k + 1][0] if k + 1 < len(done) else len(names)
        ms = round(until * 1000 / FPS) - round(i * 1000 / FPS)
        args += ["-frame", file, f"+{ms}+{x}+{y}+0+b"]
    subprocess.run(["webpmux", *args, "-loop", "0", "-o", OUT], check=True, stderr=subprocess.DEVNULL)
    for what, lossy in ("moving", True), ("sharp", False):
        of = [os.path.getsize(shot[1]) for shot in done if shot[4] == lossy]
        print(f"{len(of)} {what} frames, {sum(of) / 1e6:.1f} MB")


if __name__ == "__main__":  # those of the pool read this file too
    main()
