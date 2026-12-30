package player

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// RunTrackedMedia samples the current MPV IPC session, saving only changed
// positions periodically and once more from the last sample at process exit.
func RunTrackedMedia(cmd *exec.Cmd, resume int, launched func(), save func(int, int)) error {
	var socket string
	if runtime.GOOS == "windows" {
		socket = `\\.\pipe\aniloom-` + rand.Text()
	} else {
		dir, err := os.MkdirTemp("", "aniloom-mpv-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		socket = filepath.Join(dir, "ipc")
	}
	options := []string{"--input-ipc-server=" + socket}
	if resume > 0 {
		options = append(options, fmt.Sprintf("--start=%d", resume))
	}
	cmd.Args = append(append(cmd.Args[:1:1], options...), cmd.Args[1:]...)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	launched()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	lastWrite := time.Now()
	position, duration := 0, 0
	lastPosition, lastDuration := 0, 0
	record := func() {
		if duration > 0 && (position != lastPosition || duration != lastDuration) {
			save(position, duration)
			lastPosition, lastDuration = position, duration
			lastWrite = time.Now()
		}
	}
	for {
		select {
		case err := <-done:
			record()
			return err
		case <-ticker.C:
			pos, _ := requestMPV(socket, []any{"get_property", "time-pos"}, 350*time.Millisecond)
			dur, _ := requestMPV(socket, []any{"get_property", "duration"}, 350*time.Millisecond)
			p, posOK := pos.(float64)
			d, durOK := dur.(float64)
			if posOK && durOK && p >= 0 && d >= 1 && p <= d+1 && d < 1e7 {
				position, duration = int(p), int(d)
			}
			if time.Since(lastWrite) >= 15*time.Second {
				record()
			}
		}
	}
}
