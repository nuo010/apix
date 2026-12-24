//go:build windows

package singleinstance

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

const (
	lockfileFailImmediately = 0x00000001
	lockfileExclusiveLock   = 0x00000002
	errLockViolation        = syscall.Errno(33)
)

var (
	kernel32DLL  = syscall.NewLazyDLL("kernel32.dll")
	procLockEx   = kernel32DLL.NewProc("LockFileEx")
	procUnlockEx = kernel32DLL.NewProc("UnlockFileEx")
)

func tryLockFile(path string) (*os.File, bool, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	var ol syscall.Overlapped
	r1, _, e1 := procLockEx.Call(
		uintptr(f.Fd()),
		uintptr(lockfileExclusiveLock|lockfileFailImmediately),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	if r1 == 0 {
		_ = f.Close()
		if errors.Is(e1, errLockViolation) {
			return nil, false, nil
		}
		return nil, false, e1
	}
	return f, true, nil
}

func unlockFile(f *os.File) error {
	if f == nil {
		return nil
	}
	var ol syscall.Overlapped
	_, _, _ = procUnlockEx.Call(
		uintptr(f.Fd()),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	return f.Close()
}
