package player

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// GuardedMediaCommand accepts only the private relay's loopback URL and
// disables external references and format auto-detection in the player.
func GuardedMediaCommand(ctx context.Context, target string) (*exec.Cmd, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil {
		return nil, errors.New("guarded media requires a loopback relay")
	}
	cmd, err := MediaCommand(ctx, target)
	if err != nil {
		return nil, err
	}
	options := []string{"--no-config", "--load-scripts=no", "--ytdl=no", "--autoload-files=no",
		"--access-references=no", "--demuxer=lavf", "--demuxer-lavf-format=mov",
		"--demuxer-lavf-o=enable_drefs=0,use_absolute_path=0,protocol_whitelist=%8%http,tcp"}
	if strings.HasSuffix(u.Path, ".m3u8") {
		options[4] = "--access-references=yes" // The relay emits only its own resource paths.
		options[6] = "--demuxer-lavf-format=hls"
		options[7] = "--demuxer-lavf-o=protocol_whitelist=%8%http,tcp"
	}
	cmd.Args = append(append(cmd.Args[:1:1], options...), cmd.Args[1:]...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(value string) bool {
		key, _, _ := strings.Cut(value, "=")
		return strings.HasSuffix(strings.ToLower(key), "_proxy")
	})
	return cmd, nil
}
