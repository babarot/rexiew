//go:build unix

package replace

// inUse tells whether err is that of a file someone else has open.
func inUse(error) bool { return false }
