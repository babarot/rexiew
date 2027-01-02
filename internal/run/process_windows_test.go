package run

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/babarot/rexiew/internal/xdg"
)

// TestMain runs the test binary as a program that starts another, or as that one.
func TestMain(m *testing.M) {
	switch os.Getenv("REXIEW_TEST_TREE") {
	case "parent":
		c := exec.Command(os.Args[0])
		c.Env = append(os.Environ(), "REXIEW_TEST_TREE=child")
		c.Stdout = os.Stdout // which it then keeps open
		if err := c.Start(); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println(c.Process.Pid)
		if os.Getenv("REXIEW_TEST_LEAVE") != "" {
			os.Exit(0)
		}
		time.Sleep(time.Minute)
	case "child":
		time.Sleep(time.Minute)
	default:
		os.Exit(m.Run())
	}
}

func tree(t *testing.T, env ...string) Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Cmd{Name: self, Env: append(xdg.Env{"REXIEW_TEST_TREE=parent", "SystemRoot=" + os.Getenv("SystemRoot")}, env...)}
}

// ends tells whether the process is gone within wait.
func ends(t *testing.T, pid int, wait time.Duration) bool {
	t.Helper()
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return true
	}
	defer func() { _ = windows.CloseHandle(h) }()
	got, err := windows.WaitForSingleObject(h, uint32(wait.Milliseconds()))
	return err == nil && got == windows.WAIT_OBJECT_0
}

// TestStopsAll has a stop end what the program started too, in a group of its own
// and without one.
func TestStopsAll(t *testing.T) {
	for _, own := range []bool{false, true} {
		t.Run(fmt.Sprint(own), func(t *testing.T) {
			c := tree(t)
			c.OwnGroup = own
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			var pid int
			began := time.Now()
			err := Stream(ctx, c, func(r io.Reader) error {
				br := bufio.NewReader(r)
				if _, err := fmt.Fscan(br, &pid); err != nil {
					return err
				}
				began = time.Now()
				stop()
				_, err := io.ReadAll(br)
				return err
			})
			if !errors.Is(err, context.Canceled) || time.Since(began) > 10*time.Second {
				t.Errorf("got %v after %v", err, time.Since(began))
			}
			if pid == 0 || !ends(t, pid, 10*time.Second) {
				t.Errorf("%d is still there", pid)
			}
		})
	}
}

// TestLeavesAlone does not stop what a program leaves behind when it ends by
// itself.
func TestLeavesAlone(t *testing.T) {
	out, err := Output(t.Context(), tree(t, "REXIEW_TEST_LEAVE=1"))
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	if _, err := fmt.Sscan(string(out), &pid); err != nil {
		t.Fatal(err)
	}
	if ends(t, pid, 300*time.Millisecond) {
		t.Error("it was stopped")
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
