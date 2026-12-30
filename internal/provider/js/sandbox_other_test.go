//go:build !linux

package js

func sandboxTestChild(_, _ string) int { return 1 }
