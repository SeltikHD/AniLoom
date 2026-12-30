//go:build !linux

package js

import (
	"context"
	"os/exec"
)

func sandboxCommand(ctx context.Context, exe string, args ...string) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, exe, args...), nil
}

func Isolation() (string, bool) {
	return "process isolation only; reviewed local packages only", false
}

func limitWorker() error { return nil }
