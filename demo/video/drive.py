"""Runs Claude Code in this terminal and types into it: the prompt, and then the
review as rexiew pasted it. What it did when is added to marks, for build.py.

Usage: drive.py DIR SLOW COMMAND..."""

import fcntl
import os
import pty
import select
import struct
import sys
import termios
import time
import tty

DIR, SLOW, cmd = sys.argv[1], float(sys.argv[2]), sys.argv[3:]
PROMPT = "Add coupons, and count the quantity in Total"
review = open(f"{DIR}/review.txt").read()


def mark(name):
    with open(f"{DIR}/marks", "a") as f:
        f.write(f"{name} {time.time():.3f}\n")


def step(n):
    return os.path.exists(f"{DIR}/marks") and f"step{n} " in open(f"{DIR}/marks").read()


size = fcntl.ioctl(0, termios.TIOCGWINSZ, b"\0" * 8)
pid, fd = pty.fork()
if pid == 0:
    time.sleep(0.05)
    os.execvp(cmd[0], cmd)
fcntl.ioctl(fd, termios.TIOCSWINSZ, size)


def narrow():
    """The pane gets as narrow as it is beside rexiew; the terminal that is recorded stays as wide."""
    rows, cols, *_ = struct.unpack("HHHH", size)
    fcntl.ioctl(
        fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, int((1120 - 48) / ((3524 - 48) / cols)), 0, 0)
    )


old = termios.tcgetattr(0)
tty.setraw(0)


def script():
    """Yields how long to wait, or a condition to wait for."""
    mark("start")
    yield 2.0 * SLOW
    mark("typing")
    for c in PROMPT:
        os.write(fd, c.encode())
        yield 0.043 * SLOW
    yield 0.35 * SLOW
    os.write(fd, b"\r")
    mark("prompt")
    yield lambda: step(4)
    yield 0.9 * SLOW
    narrow()
    mark("narrow")
    yield 1.6 * SLOW
    os.write(fd, b"\x1b[200~" + review.encode() + b"\x1b[201~")
    mark("pasted")
    yield 0.25 * SLOW
    os.write(fd, b"\r")
    mark("sent")
    yield lambda: step(7)
    yield 3.0 * SLOW
    mark("end")


run, wait, since = script(), 0, time.time()
try:
    while True:
        if wait() if callable(wait) else time.time() - since >= wait:
            try:
                wait, since = next(run), time.time()
            except StopIteration:
                break
        for f in select.select([0, fd], [], [], 0.01)[0]:
            os.write(1 if f == fd else fd, os.read(f, 65536))
    time.sleep(30)
except OSError:
    pass
finally:
    termios.tcsetattr(0, termios.TCSADRAIN, old)
    try:
        os.kill(pid, 15)
    except OSError:
        pass
