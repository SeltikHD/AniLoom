//go:build linux

package js

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

func sandboxCommand(ctx context.Context, exe string, args ...string) (*exec.Cmd, error) {
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, fmt.Errorf("provider sandbox requires Bubblewrap (bwrap)")
	}
	options := []string{"--unshare-all", "--unshare-user", "--disable-userns", "--die-with-parent", "--new-session",
		"--cap-drop", "ALL", "--clearenv", "--ro-bind", exe, "/worker",
		"--ro-bind-try", "/lib", "/lib", "--ro-bind-try", "/lib64", "/lib64", "--"}
	return exec.CommandContext(ctx, bwrap, append(options, append([]string{"/worker"}, args...)...)...), nil
}

var probeSandbox = sync.OnceValue(func() bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	cmd, err := sandboxCommand(ctx, exe, WorkerArg)
	if err != nil {
		return false
	}
	cmd.Env = []string{}
	cmd.Stdin = strings.NewReader("{\"Script\":\"function probe(){return true}\",\"Method\":\"probe\"}\n")
	data, err := cmd.Output()
	var message workerMessage
	return err == nil && json.Unmarshal(data, &message) == nil && message.Reply != nil && string(message.Reply.Result) == "true"
})

func Isolation() (string, bool) {
	if probeSandbox() {
		return "Linux Bubblewrap namespaces; 256 MiB data limit; brokered HTTP", true
	}
	return "unavailable: Bubblewrap or unprivileged namespaces unavailable", false
}

func limitWorker() error {
	for resource, value := range map[int]uint64{unix.RLIMIT_DATA: 256 << 20, unix.RLIMIT_CPU: 3, unix.RLIMIT_CORE: 0} {
		if err := unix.Setrlimit(resource, &unix.Rlimit{Cur: value, Max: value}); err != nil {
			return fmt.Errorf("worker resource limit: %w", err)
		}
	}
	return nil
}
