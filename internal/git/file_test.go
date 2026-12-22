package git

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
)

// A repository can hold a link to a secret of the user, or to a device that
// never ends.
func TestReadFileOnlyWhatIsInTheRepository(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, filepath.Dir(dir), "secret", "secret\n")
	secret := filepath.Join(filepath.Dir(dir), "secret")
	gittest.Write(t, dir, "sub/x", "x\n")
	symlink(t, secret, filepath.Join(dir, "to-secret"))
	symlink(t, "../secret", filepath.Join(dir, "up-to-secret"))
	symlink(t, "..", filepath.Join(dir, "up"))
	symlink(t, "/dev/zero", filepath.Join(dir, "to-zero"))
	symlink(t, "sub", filepath.Join(dir, "to-sub"))
	symlink(t, "a.txt", filepath.Join(dir, "to-a"))
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../secret", secret, "to-secret", "up-to-secret", "up/secret", "to-zero", "to-sub", "sub", "pipe", "gone", ""} {
		if c, _, err := r.ReadFile(path); err == nil {
			t.Errorf("ReadFile(%q) = %q, want an error", path, c.Text)
		}
	}
	for path, want := range map[string]string{"a.txt": "one\n", "to-a": "one\n", "to-sub/x": "x\n"} {
		if c, skip, err := r.ReadFile(path); c.Text != want || skip != NotSkipped || err != nil {
			t.Errorf("ReadFile(%q) = %q, %d, %v; want %q", path, c.Text, skip, err, want)
		}
	}
}

// waitFor waits until the file path is there.
func waitFor(t *testing.T, path string) {
	t.Helper()
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		select {
		case <-t.Context().Done():
			t.Fatalf("no %s", path)
		case <-time.After(5 * time.Millisecond):
		}
	}
}
