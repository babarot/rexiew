package markdown

import (
	"syscall"
	"testing"
	"time"
)

// used is how much of the processors the test has taken so far.
func used(t *testing.T) time.Duration {
	t.Helper()
	var created, ended, kernel, user syscall.Filetime
	self, err := syscall.GetCurrentProcess()
	if err == nil {
		err = syscall.GetProcessTimes(self, &created, &ended, &kernel, &user)
	}
	if err != nil {
		t.Fatal(err)
	}
	// In steps of 100 ns. Nanoseconds would count from another year.
	ticks := func(f syscall.Filetime) int64 { return int64(f.HighDateTime)<<32 | int64(f.LowDateTime) }
	return time.Duration(100 * (ticks(kernel) + ticks(user)))
}
