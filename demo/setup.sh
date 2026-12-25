#!/usr/bin/env bash
# Make what a demo is recorded in, in a folder that is there and empty: the
# rexiew that is given, the stand-ins for rex, gh and the agent, a home, and a
# made-up repository. Its branch has two commits and a pull request, and a coding
# agent has just added coupons on top. The program start in it runs a command in
# that repository, with nothing of the real home and environment.
#
# Usage: setup.sh DIR REXIEW
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
dir="$(cd "$1" && pwd -P)"
repo="$dir/shop"
mkdir -p "$dir/bin" "$dir/rex" "$dir/home" "$dir/tmp" "$repo/cart"

cp "$2" "$dir/bin/rexiew"
ln -s "$(command -v git)" "$dir/bin/git"
cp "$root/demo/rex" "$dir/rex/rex"
cp "$root/demo/reply" "$dir/rex/reply"
cp "$root/demo/gh" "$dir/bin/gh"
cp "$root/demo/agent" "$dir/bin/agent"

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
git -C "$repo" remote add origin https://github.com/shop/shop
git -C "$repo" update-ref refs/remotes/origin/main main
git -C "$repo" symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/main

# What is on the branch already.
git -C "$repo" switch -q -c shipping
cat >"$repo/cart/shipping.go" <<'EOF2'
package cart

// Shipping is what it costs to send the cart, in cents.
func (c *Cart) Shipping() int {
	if c.Total() > 5000 {
		return 0
	}
	return 490
}
EOF2
git -C "$repo" add .
git -C "$repo" commit -q -m "Charge for shipping"
cat >"$repo/cart/shipping_test.go" <<'EOF2'
package cart

import "testing"

func TestShipping(t *testing.T) {
	var c Cart
	c.Add(Item{SKU: "mug", Price: 1200, Qty: 1})
	if got := c.Shipping(); got != 490 {
		t.Errorf("got %d", got)
	}
}
EOF2
cat >>"$repo/README.md" <<'EOF2'

## Shipping

| Total | Shipping |
|---|---|
| up to 50.00 | 4.90 |
| more | free |
EOF2
git -C "$repo" add .
git -C "$repo" commit -q -m "Test and explain shipping"
git -C "$repo" update-ref refs/remotes/origin/shipping shipping
git -C "$repo" config branch.shipping.remote origin
git -C "$repo" config branch.shipping.merge refs/heads/shipping

# The answers of the stand-in for gh.
ago() { # minutes
	local at=$(($(date +%s) - $1 * 60))
	date -u -r "$at" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -d "@$at" +%Y-%m-%dT%H:%M:%SZ
}
for answer in find read; do
	sed -e "s/@HEAD@/$(git -C "$repo" rev-parse HEAD)/g" -e "s/@3h@/$(ago 180)/g" -e "s/@1h@/$(ago 60)/g" \
		-e "s/@40m@/$(ago 40)/g" -e "s/@38m@/$(ago 38)/g" -e "s/@20m@/$(ago 20)/g" "$root/demo/pull/$answer.json" >"$dir/bin/$answer.json"
done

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
# as the agent leaves it after the review. What it replies is there already.
printf '%s' "$repo" >"$dir/rex/repository"
echo idle >"$dir/rex/state"
: >"$dir/rex/events"
sed 's|return sum - c.coupon|return max(sum-c.coupon, 0) // a coupon never pays out|' \
	"$repo/cart/cart.go" >"$dir/rex/fixed"
