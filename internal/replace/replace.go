// Package replace puts a file in the place of another that other programs can
// have open, and reads one that can be replaced meanwhile.
//
// On Windows, a file that someone has open cannot be replaced or removed, and
// one that is being replaced cannot be opened. That is over in some
// milliseconds, be it another rexiew that reads the file or a virus scanner, so
// everything here is tried again for a while. Elsewhere none of it happens.
package replace

import (
	"io/fs"
	"os"
	"time"
)

// patience is how long a file may be in use.
const patience = 2 * time.Second

// Rename is os.Rename, which replaces what is at to.
func Rename(from, to string) error {
	return again(func() error { return os.Rename(from, to) })
}

// Remove is os.Remove.
func Remove(path string) error {
	return again(func() error { return os.Remove(path) })
}

// ReadFile is os.ReadFile, and does not keep another from replacing the file
// meanwhile.
func ReadFile(path string) (b []byte, err error) {
	err = again(func() error {
		b, err = readFile(path)
		return err
	})
	return b, err
}

// Stat is os.Stat, and what it gives is the same for os.SameFile later on, when
// another file is at path.
func Stat(path string) (fi fs.FileInfo, err error) {
	err = again(func() error {
		fi, err = os.Stat(path)
		return err
	})
	if err == nil {
		// Windows looks up which file it is at the first comparison, by the path.
		os.SameFile(fi, fi)
	}
	return fi, err
}

// again does what can fail because the file is in use until it does not.
func again(do func() error) error {
	end := time.Now().Add(patience)
	for pause := time.Millisecond; ; pause = min(2*pause, 50*time.Millisecond) {
		err := do()
		if err == nil || !inUse(err) || time.Now().After(end) {
			return err
		}
		time.Sleep(pause)
	}
}
