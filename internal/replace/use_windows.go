package replace

import (
	"errors"
	"io"
	"os"

	"golang.org/x/sys/windows"
)

// inUse tells whether err is that of a file someone else has open. A file that
// is open when it is replaced is ERROR_ACCESS_DENIED, which is also the error of
// one that the user may not write.
func inUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}

// readFile is os.ReadFile, but for how the file is opened. Another can replace or
// remove it meanwhile, which os.Open keeps it from. And a file that someone shares
// with nobody is in use for an administrator too, whom os.Open can let read half
// of what is being written.
func readFile(path string) ([]byte, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(h), path)
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}
