package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"aniloom.local/aniloom/internal/player"
	"aniloom.local/aniloom/internal/provider"
)

func (a App) play(ctx context.Context, playback provider.Playback, dryRun bool) error {
	var command *exec.Cmd
	var err error
	switch playback.Type {
	case provider.LocalFile:
		if !filepath.IsAbs(playback.Target) {
			return fmt.Errorf("expected an absolute local media path")
		}
	case provider.AuthorizedStream, provider.ExternalURL:
		u, parseErr := url.Parse(playback.Target)
		if parseErr != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return fmt.Errorf("expected an HTTPS playback URL")
		}
	default:
		return fmt.Errorf("unknown playback type %q", playback.Type)
	}
	if dryRun {
		return json.NewEncoder(a.out).Encode(playback)
	}
	switch playback.Type {
	case provider.LocalFile, provider.AuthorizedStream:
		command, err = player.MediaCommand(ctx, playback.Target)
	case provider.ExternalURL:
		switch runtime.GOOS {
		case "darwin":
			command = exec.CommandContext(ctx, "open", playback.Target)
		case "windows":
			command = exec.CommandContext(ctx, "rundll32.exe", "url.dll,FileProtocolHandler", playback.Target)
		default:
			command = exec.CommandContext(ctx, "xdg-open", playback.Target)
		}
	}
	if err != nil {
		return err
	}
	command.Stdin = os.Stdin
	command.Stdout = a.diagnostic
	command.Stderr = a.diagnostic
	if err := command.Run(); err != nil {
		return fmt.Errorf("launch %s: %w", playback.Type, err)
	}
	return nil
}
