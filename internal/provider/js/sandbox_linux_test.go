//go:build linux

package js

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func sandboxTestChild(path, addr string) int {
	if os.Getenv("ANILOOM_TEST_ISOLATION") != "" {
		return 2
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return 3
	}
	if conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
		conn.Close()
		return 4
	}
	if err := limitWorker(); err != nil {
		return 5
	}
	var lim unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_DATA, &lim); err != nil || lim.Max != 256<<20 {
		return 6
	}
	mem, err := unix.Mmap(-1, 0, 300<<20, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANON)
	if err == nil {
		unix.Munmap(mem)
		return 7
	}
	if !errors.Is(err, unix.ENOMEM) {
		return 8
	}
	return 0
}

func TestLinuxSandboxFilesystemNetworkAndMemory(t *testing.T) {
	needSandbox(t)
	t.Setenv("ANILOOM_TEST_ISOLATION", "fixture")
	file := filepath.Join(t.TempDir(), "private")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	cmd, err := sandboxCommand(ctx, exe, "--sandbox-test", file, listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
