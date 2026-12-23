package app

import (
	"testing"
	"time"
)

// TestLeaseEndsLate has a signal that was sent while an editor had the terminal,
// and arrives just after, still be for the editor.
func TestLeaseEndsLate(t *testing.T) {
	t.Parallel()
	var l lease
	now := time.Now()
	if l.covers(now) {
		t.Error("it covers a time before any editor")
	}
	l.begin()
	if !l.covers(now.Add(1000 * time.Hour)) {
		t.Error("it ends while the editor runs")
	}
	before := time.Now()
	l.end()
	if !l.covers(before.Add(late/2)) || l.covers(time.Now().Add(2*late)) {
		t.Error("it is to end a moment after the editor")
	}
}
