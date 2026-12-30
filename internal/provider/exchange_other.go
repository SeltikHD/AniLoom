//go:build !linux

package provider

import "errors"

func exchangePackage(_, _ string) error {
	return errors.New("atomic provider updates are currently available on Linux")
}

func lockPackage(_, _ string) (func(), error) {
	return func() {}, nil
}
