"""Stands in for the model: answers Claude Code on localhost, always with the same.

It adds the coupons, and once it is given the review it mends them and replies. When
it did something is added to marks, for build.py, and the port it is at is in port.

Usage: model.py DIR SLOW, where DIR has the repository in shop"""

import http.server
import json
import os
import re
import sys
import time

DIR, SLOW = sys.argv[1], float(sys.argv[2])
HERE = os.path.dirname(os.path.abspath(__file__))
F = f"{DIR}/shop/cart/cart.go"
FIELDS = ("\titems []Item\n}", "\titems  []Item\n\tcoupon int // in cents\n}")
TOTAL_OLD = """// Total is the price of the whole cart, in cents.
func (c *Cart) Total() int {
	sum := 0
	for _, it := range c.items {
		sum += it.Price
	}
	return sum
}"""
TOTAL_NEW = """// Redeem takes the value of a coupon off the total.
func (c *Cart) Redeem(cents int) {
	c.coupon += cents
}

// Total is the price of the whole cart, in cents.
func (c *Cart) Total() int {
	sum := 0
	for _, it := range c.items {
		sum += it.Price * it.Qty
	}
	return sum - c.coupon
}"""
edit = lambda old, new: ("Edit", dict(file_path=F, old_string=old, new_string=new, replace_all=False))
test = ("Bash", dict(command="go test ./...", description="Run the tests"))


def reply():
    """The command that the review asks for, with the ID that is in it."""
    ref = re.search(r"Reply ID: (\S+)", open(f"{DIR}/review.txt").read())[1]
    says = open(f"{HERE}/../reply").read().strip()
    return "Bash", dict(command=f"rexiew reply {ref} <<'EOF'\n{says}\nEOF", description="Reply to the comment")


# (seconds before the answer, a tool to use or a text)
SCRIPT = [
    (0.6, ("Read", dict(file_path=F))),
    (0.5, edit(*FIELDS)),
    (0.5, edit(TOTAL_OLD, TOTAL_NEW)),
    (0.4, test),
    (0.5, "A coupon comes off the total, and `Total` counts the quantity. The tests pass."),
    (3.6, edit("return sum - c.coupon", "return max(sum-c.coupon, 0) // a coupon never pays out")),
    (0.4, test),
    (0.4, reply()),
    (1.2, "The total stops at zero now, and I replied to your comment."),
]


def mark(name):
    with open(f"{DIR}/marks", "a") as f:
        f.write(f"{name} {time.time():.3f}\n")


class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def reply(self, code, body, kind="application/json"):
        body = body if isinstance(body, bytes) else json.dumps(body).encode()
        self.send_response(code)
        self.send_header("content-type", kind)
        self.send_header("content-length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def note(self, what):
        with open(f"{DIR}/requests", "a") as f:
            f.write(f"{self.command} {self.path} {what}\n")

    def do_HEAD(self):
        self.note("")
        self.reply(200, b"")

    def do_GET(self):
        self.note("")
        self.reply(404, {"type": "error", "error": {"type": "not_found_error", "message": "none"}})

    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers.get("content-length", 0))) or b"{}")
        if "/v1/messages" not in self.path:
            self.note("")
            return self.reply(404, {})
        if "count_tokens" in self.path:
            self.note("")
            return self.reply(200, {"input_tokens": 100})
        names = {t.get("name") for t in req.get("tools", [])}
        if {"Edit", "Bash"} <= names:
            n = sum(1 for m in req["messages"] if m["role"] == "assistant")
            wait, what = SCRIPT[min(n, len(SCRIPT) - 1)]
            self.note(f"step {n}")
            time.sleep(wait * SLOW)
            mark(f"step{n}")
        else:
            what = "Shop cart"
            self.note("side")
        tool = not isinstance(what, str)
        block = (
            dict(type="tool_use", id=f"toolu_{time.time_ns()}", name=what[0], input={})
            if tool
            else dict(type="text", text="")
        )
        usage = dict(
            input_tokens=1200, output_tokens=1, cache_creation_input_tokens=0, cache_read_input_tokens=0
        )
        msg = dict(
            id=f"msg_{time.time_ns()}",
            type="message",
            role="assistant",
            model=req.get("model"),
            content=[],
            stop_reason=None,
            stop_sequence=None,
            usage=usage,
        )
        stop = "tool_use" if tool else "end_turn"
        if not req.get("stream"):
            full = dict(block, input=what[1]) if tool else dict(type="text", text=what)
            return self.reply(200, dict(msg, content=[full], stop_reason=stop))
        delta = (
            dict(type="input_json_delta", partial_json=json.dumps(what[1]))
            if tool
            else dict(type="text_delta", text=what)
        )
        events = [
            dict(type="message_start", message=msg),
            dict(type="content_block_start", index=0, content_block=block),
            dict(type="content_block_delta", index=0, delta=delta),
            dict(type="content_block_stop", index=0),
            dict(
                type="message_delta",
                delta=dict(stop_reason=stop, stop_sequence=None),
                usage=dict(output_tokens=90),
            ),
            dict(type="message_stop"),
        ]
        self.reply(
            200,
            "".join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n" for e in events).encode(),
            "text/event-stream",
        )


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
with open(f"{DIR}/port", "w") as f:
    f.write(str(server.server_port))
server.serve_forever()
