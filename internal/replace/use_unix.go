//go:build unix

package replace

import "os"

// inUse tells whether err is that of a file someone else has open.
func inUse(error) bool { return false }

func rename(from, to string) error { return os.Rename(from, to) }

func readFile(path string) ([]byte, error) { return os.ReadFile(path) }
