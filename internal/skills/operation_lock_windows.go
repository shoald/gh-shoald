package skills

import (
	"errors"
	"io"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func openChildDirectory(
	parent *os.File,
	name string,
	disposition, options, share uint32,
) (windows.Handle, error) {
	child, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, err
	}

	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(parent.Fd()),
		ObjectName:    child,
		Attributes:    windows.OBJ_CASE_INSENSITIVE,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))

	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(
		&handle, windows.DELETE|windows.SYNCHRONIZE, &attrs, &status,
		nil, 0, share, disposition,
		windows.FILE_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|
			windows.FILE_SYNCHRONOUS_IO_NONALERT|options, 0, 0,
	)
	runtime.KeepAlive(parent)
	return handle, err
}

type windowsGuard windows.Handle

func (g windowsGuard) Close() error {
	return windows.CloseHandle(windows.Handle(g))
}

func tryRepositoryLock(root *os.Root) (io.Closer, error) {
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()

	handle, err := openChildDirectory(
		dir, ".shoald-skills-lock", windows.FILE_CREATE,
		windows.FILE_DELETE_ON_CLOSE, 0,
	)
	if errors.Is(err, windows.STATUS_OBJECT_NAME_COLLISION) ||
		errors.Is(err, windows.STATUS_SHARING_VIOLATION) ||
		errors.Is(err, windows.STATUS_DELETE_PENDING) {
		return nil, errRepositoryBusy
	}
	if err != nil {
		return nil, err
	}
	return windowsGuard(handle), nil
}
