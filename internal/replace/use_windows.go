package replace

import (
	"errors"
	"io"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// inUse tells whether err is that of a file someone else has open. A file that
// is open when it is replaced is ERROR_ACCESS_DENIED, which is also the error of
// one that the user may not write.
func inUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}

// rename is os.Rename, and can replace a file that others read who let it be
// removed, as readFile does. Without that, enough readers would keep it from ever
// being replaced.
func rename(from, to string) error {
	err := os.Rename(from, to)
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) || renameOpen(from, to) != nil {
		return err // not every file system can do the other
	}
	return nil
}

// renameInfo is FILE_RENAME_INFO. The name goes on after it.
type renameInfo struct {
	flags  uint32
	root   windows.Handle
	length uint32 // of the name, in bytes and without the zero at its end
	name   [1]uint16
}

// renameOpen replaces to although it is open: who has it open keeps the old one.
func renameOpen(from, to string) error {
	path, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	name, err := windows.UTF16FromString(to)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(path, windows.DELETE|windows.SYNCHRONIZE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	at := unsafe.Offsetof(renameInfo{}.name)
	size := max(at+uintptr(len(name))*2, unsafe.Sizeof(renameInfo{}))
	buf := make([]uint64, (size+7)/8) // as a handle is aligned
	info := (*renameInfo)(unsafe.Pointer(&buf[0]))
	info.flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
	info.length = uint32(len(name)-1) * 2 //nolint:gosec // a path is not that long
	copy(unsafe.Slice((*uint16)(unsafe.Add(unsafe.Pointer(info), at)), len(name)), name)
	return windows.SetFileInformationByHandle(h, windows.FileRenameInfoEx, (*byte)(unsafe.Pointer(info)), uint32(size)) //nolint:gosec // as above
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
