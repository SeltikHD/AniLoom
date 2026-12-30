//go:build linux

package provider

import (
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
)

func exchangePackage(stage, installed string) error {
	return unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, installed, unix.RENAME_EXCHANGE)
}

func lockPackage(dir, id string) (func(), error) {
	file, err := os.OpenFile(filepath.Join(dir, ".lock-"+id), os.O_CREATE|os.O_RDONLY, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX); err != nil {
		file.Close()
		return nil, err
	}
	return func() { _ = file.Close() }, nil
}
