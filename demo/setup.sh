#!/usr/bin/env bash
# Make what the demo is recorded in, in a folder that is there and empty:
# rexiew, the stand-in for rex, a home, and a made-up repository in which a
# coding agent has just added coupons. The program start in it runs a command
# in that repository, with nothing of the real home and environment.
#
# Usage: setup.sh DIR
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
dir="$(cd "$1" && pwd -P)"
repo="$dir/shop"
mkdir -p "$dir/bin" "$dir/rex" "$dir/home" "$dir/tmp" "$repo/cart"

(cd "$root" && CGO_ENABLED=0 go build -trimpath -o "$dir/bin/rexiew" .)
ln -s "$(command -v git)" "$dir/bin/git"
cp "$root/demo/rex" "$dir/rex/rex"

cat >"$dir/start" <<EOF2
#!/bin/sh
cd '$repo' && exec env -i HOME='$dir/home' TMPDIR='$dir/tmp' \\
	PATH='$dir/rex:$dir/bin:/usr/bin:/bin' REX_BIN_DIR='$dir/rex' REX_BLOCK=self \\
	GIT_CONFIG_NOSYSTEM=1 TERM=xterm-256color COLORTERM=truecolor LANG=en_US.UTF-8 \\
	PS1='\$ ' "\$@"
EOF2
chmod +x "$dir/start"

cat >"$repo/README.md" <<'EOF2'
# shop

The cart of a made-up shop. Prices are in cents.
EOF2
cat >"$repo/cart/cart.go" <<'EOF2'
// Package cart adds up what a customer is about to buy.
package cart

// Item is one line of the cart.
type Item struct {
	SKU   string
	Price int // in cents
	Qty   int
}

// Cart is what the customer has chosen so far.
type Cart struct {
	items []Item
}

// Add puts an item into the cart.
func (c *Cart) Add(it Item) {
	c.items = append(c.items, it)
}

// Total is the price of the whole cart, in cents.
func (c *Cart) Total() int {
	sum := 0
	for _, it := range c.items {
		sum += it.Price
	}
	return sum
}
EOF2
cat >"$repo/cart/cart_test.go" <<'EOF2'
package cart

import "testing"

func TestTotal(t *testing.T) {
	var c Cart
	c.Add(Item{SKU: "mug", Price: 1200, Qty: 1})
	if got := c.Total(); got != 1200 {
		t.Errorf("got %d", got)
	}
}
EOF2
git -C "$repo" init -q -b main
git -C "$repo" add .
git -C "$repo" commit -q -m "Add the cart"

# What the agent did, and is about to be reviewed.
cat >"$repo/cart/cart.go" <<'EOF2'
// Package cart adds up what a customer is about to buy.
package cart

// Item is one line of the cart.
type Item struct {
	SKU   string
	Price int // in cents
	Qty   int
}

// Cart is what the customer has chosen so far.
type Cart struct {
	items  []Item
	coupon int // in cents
}

// Add puts an item into the cart.
func (c *Cart) Add(it Item) {
	c.items = append(c.items, it)
}

// Redeem takes the value of a coupon off the total.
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
}
EOF2
cat >>"$repo/cart/cart_test.go" <<'EOF2'

func TestRedeem(t *testing.T) {
	var c Cart
	c.Add(Item{SKU: "mug", Price: 1200, Qty: 2})
	c.Redeem(500)
	if got := c.Total(); got != 1900 {
		t.Errorf("got %d", got)
	}
}
EOF2

# What the stand-in for rex has: where the agent works, how it is, and the file
# as the agent leaves it after the review.
printf '%s' "$repo" >"$dir/rex/repository"
echo idle >"$dir/rex/state"
: >"$dir/rex/events"
sed 's|return sum - c.coupon|return max(sum-c.coupon, 0) // a coupon never pays out|' \
	"$repo/cart/cart.go" >"$dir/rex/fixed"
