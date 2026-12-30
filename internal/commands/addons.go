package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SeltikHD/AniLoom/internal/provider/stremio"
)

func (a App) addonCommand(ctx context.Context, args []string) error {
	store, err := a.providerStore()
	if err != nil {
		return err
	}
	dir := filepath.Join(store.Dir, ".addons")
	if len(args) == 1 && args[0] == "list" {
		return a.providerJSON(a.addonConfigs())
	}
	if len(args) < 2 {
		return errors.New("usage: aniloom providers addons list|add ID MANIFEST [ORIGINS...] --approve|remove ID")
	}
	id := args[1]
	if filepath.Base(id) != id || id == "." || id == ".." || id == "" {
		return errors.New("invalid addon ID")
	}
	file := filepath.Join(dir, id+".json")
	switch args[0] {
	case "remove":
		if len(args) != 2 {
			return errors.New("usage: aniloom providers addons remove ID")
		}
		return os.Remove(file)
	case "add":
		if len(args) < 4 || args[len(args)-1] != "--approve" {
			return errors.New("review and approve the manifest origin and each playback origin with --approve")
		}
		cfg := stremio.Config{ID: id, Manifest: args[2], PlaybackOrigins: args[3 : len(args)-1]}
		addon, err := stremio.New(cfg)
		if err != nil {
			return err
		}
		if _, err := store.Info(addon.Metadata().ID); err == nil {
			return errors.New("a provider already uses this addon ID")
		}
		if err := addon.Load(ctx); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		err = json.NewEncoder(f).Encode(addon.ReviewedConfig())
		if err := errors.Join(err, f.Close()); err != nil {
			_ = os.Remove(file)
			return err
		}
		_, err = fmt.Fprintf(a.out, "Approved addon %s\n", addon.Metadata().ID)
		return err
	default:
		return errors.New("unknown addons command")
	}
}

func (a App) addonConfigs() []stremio.Config {
	store, err := a.providerStore()
	if err != nil {
		return nil
	}
	dir := filepath.Join(store.Dir, ".addons")
	files, _ := os.ReadDir(dir)
	var configs []stremio.Config
	for _, f := range files {
		if f.Type() != 0 || filepath.Ext(f.Name()) != ".json" {
			continue
		}
		info, err := f.Info()
		if err != nil || info.Size() > 16384 {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, f.Name()))
		var cfg stremio.Config
		if err == nil && json.Unmarshal(body, &cfg) == nil {
			configs = append(configs, cfg)
		}
	}
	return configs
}
