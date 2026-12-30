package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/SeltikHD/AniLoom/internal/tracking"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/SeltikHD/AniLoom/internal/player"
	"github.com/SeltikHD/AniLoom/internal/provider"
)

func (a App) play(ctx context.Context, playback provider.Playback, dryRun bool, entry tracking.Watching, resume int, prefs playbackPreferences) error {
	var command *exec.Cmd
	var err error
	switch playback.Type {
	case provider.LocalFile:
		if !filepath.IsAbs(playback.Target) {
			return fmt.Errorf("expected an absolute local media path")
		}
	case provider.AuthorizedStream, provider.ExternalURL:
		u, parseErr := url.Parse(playback.Target)
		if parseErr != nil || (u.Scheme != "https" && !(playback.Type == provider.AuthorizedStream && u.Scheme == "http" && (dryRun || u.Hostname() == "127.0.0.1"))) || u.Hostname() == "" || u.User != nil {
			return fmt.Errorf("expected an HTTPS playback URL")
		}
	default:
		return fmt.Errorf("unknown playback type %q", playback.Type)
	}
	if dryRun {
		return json.NewEncoder(a.out).Encode(playback)
	}
	switch playback.Type {
	case provider.LocalFile:
		command, err = player.MediaCommand(ctx, playback.Target)
	case provider.AuthorizedStream:
		command, err = player.GuardedMediaCommand(ctx, playback.Target)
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

	if playback.Type != provider.ExternalURL {
		command.Args = append(append(command.Args[:1:1], prefs.mpvArgs()...), command.Args[1:]...)
	}
	command.Stdin = os.Stdin
	command.Stdout = a.diagnostic
	command.Stderr = a.diagnostic
	track := tracking.IsCgoEnabled && entry.Provider != ""
	entry.State = "launched"
	record := func() {
		save, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if err := tracking.SaveWatching(save, entry); err != nil {
			fmt.Fprintf(a.diagnostic, "Saving watch history: %v\n", err)
		}
	}
	if track && playback.Type != provider.ExternalURL {
		return player.RunTrackedMedia(command, resume, record, func(position, duration int) {
			entry.Position, entry.Duration = position, duration
			entry.State = "in-progress"
			if position*100 >= duration*90 {
				entry.State = "watched"
			}
			record()
		})
	}
	if err := command.Run(); err != nil {
		return fmt.Errorf("launch %s: %w", playback.Type, err)
	}
	if track {
		record()
	}
	return nil
}
