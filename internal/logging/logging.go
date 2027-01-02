// Package logging makes the logger rexiew writes its log file with: JSON
// lines through log/slog, to a file under the state directory, never to the
// terminal the screen is drawn on.
//
// The logger is made once, in the app package, and passed down; packages add
// what they know with With and never keep a logger of their own in a package
// variable. What the user types in a comment or a search is never logged.
package logging

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// Attribute keys every package uses, so a log line can be searched by them.
const (
	// KeyRun tells apart the runs writing to the one file: rexiew is often
	// open in several panes.
	KeyRun     = "run"
	KeyVersion = "version"
	KeyError   = "error"
	// KeyStderr is all that a program wrote to stderr, where the error has
	// one line of it.
	KeyStderr = "stderr"
	// KeyPath is a file of the repository.
	KeyPath = "path"
	// KeyFile is a file of rexiew's own.
	KeyFile = "file"

	// KeyAgent is the block that rexiew was opened beside, and KeyFailed
	// whether it ended with an error.
	KeyAgent  = "agent"
	KeyFailed = "failed"
	// KeyAction is what a key or a press asked for, by its name in the settings.
	KeyAction = "action"
	// KeyWhat is what was run when it panicked, and KeyStack where that was.
	KeyWhat  = "what"
	KeyStack = "stack"

	// KeyComments and KeyReplies are how many there were, and KeyKept how many
	// comments a reply kept from being dismissed. What they say is not logged.
	KeyComments = "comments"
	KeyReplies  = "replies"
	KeyKept     = "kept"

	// KeyJob is the turn of an agent that a snapshot is for, KeyWritten whether
	// files were written while it was taken, KeyTree the snapshot, and
	// KeyRunning whether the turn goes on.
	KeyJob     = "job"
	KeyWritten = "written meanwhile"
	KeyTree    = "tree"
	KeyRunning = "running"

	// KeyPart is a part of a pull request.
	KeyPart = "part"
)

// Rotation defaults: the file is moved aside when it is over MaxSize at
// startup, and Keep old files are kept.
const (
	DefaultMaxSize = 10 << 20
	DefaultKeep    = 3
)

// Path is the log file under the state directory.
func Path(stateDir string) string {
	return filepath.Join(stateDir, "logs", "rexiew.log")
}

// ParseLevel reads a level as written in the environment: debug, info, warn
// or error, and info when it is empty.
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info", "":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return slog.LevelInfo, fmt.Errorf("%q is not a log level: debug, info, warn or error", s)
}

// Options say where and what to log.
type Options struct {
	Path  string
	Level slog.Leveler
	// MaxSize and Keep control rotation at startup; the defaults when zero.
	MaxSize int64
	Keep    int
}

// Open rotates the log file if it has grown past MaxSize, opens it for
// appending, and returns a logger writing JSON lines to it. Only the user can
// read the file, since it names their repositories and files. Closing the
// returned closer closes the file.
func Open(o Options) (*slog.Logger, io.Closer, error) {
	if o.MaxSize <= 0 {
		o.MaxSize = DefaultMaxSize
	}
	if o.Keep <= 0 {
		o.Keep = DefaultKeep
	}
	if err := os.MkdirAll(filepath.Dir(o.Path), 0o700); err != nil {
		return nil, nil, err
	}
	if err := rotate(o.Path, o.MaxSize, o.Keep); err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(o.Path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, err
	}
	return New(f, o.Level), f, nil
}

// New returns a logger writing JSON lines to w at level and above.
func New(w io.Writer, level slog.Leveler) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level}))
}

// rotate moves path to path.1, path.1 to path.2 and so on, dropping the
// oldest beyond keep, when path is larger than limit. Another rexiew may
// have the file open; it goes on writing to the file moved aside. One
// starting at the same moment may have moved a file first, so a file that is
// gone is no error.
//
// Windows does not let go of a file that is open. So it is moved first, before any
// other, and when that fails it just gets longer until a start that finds it
// free.
func rotate(path string, limit int64, keep int) error {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() <= limit {
		return nil
	}
	old := func(n int) string { return fmt.Sprintf("%s.%d", path, n) }
	if err := os.Rename(path, old(0)); err != nil {
		return nil
	}
	if err := os.Remove(old(keep)); err != nil && !os.IsNotExist(err) {
		return err
	}
	for n := keep - 1; n >= 0; n-- {
		if err := os.Rename(old(n), old(n+1)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// NewID returns a short random ID for a run.
func NewID() string {
	var b [4]byte
	_, _ = rand.Read(b[:]) // never fails
	return hex.EncodeToString(b[:])
}
