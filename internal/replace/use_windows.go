package replace

import (
	"errors"

	"golang.org/x/sys/windows"
)

// inUse tells whether err is that of a file someone else has open. A file that
// is open when it is replaced is ERROR_ACCESS_DENIED, which is also the error of
// one that the user may not write.
func inUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}
