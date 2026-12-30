package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"

	"github.com/SeltikHD/AniLoom/internal/provider/js"
	"github.com/SeltikHD/AniLoom/internal/tui"
)

type playbackPreferences struct {
	Height    int    `json:"height"`
	Audio     string `json:"audio"`
	Subtitles string `json:"subtitles"`
	Manual    bool   `json:"manual_hls"`
}

var languageTag = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{1,8})*$`)

func (p playbackPreferences) validate() error {
	if p.Height < 0 || p.Height > 4320 {
		return errors.New("resolution must be 0 (Auto) through 4320")
	}
	if (p.Audio != "" && !languageTag.MatchString(p.Audio)) ||
		(p.Subtitles != "" && p.Subtitles != "off" && !languageTag.MatchString(p.Subtitles)) {
		return errors.New("use a language tag such as ja or pt-BR, or off for subtitles")
	}
	return nil
}

func preferencesPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "aniloom", "playback.json"), nil
}

func loadPreferences() (playbackPreferences, error) {
	var p playbackPreferences
	path, err := preferencesPath()
	if err != nil {
		return p, err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	defer f.Close()
	if err := json.NewDecoder(io.LimitReader(f, 4096)).Decode(&p); err != nil {
		return p, err
	}
	return p, p.validate()
}

func savePreferences(p playbackPreferences) error {
	if err := p.validate(); err != nil {
		return err
	}
	path, err := preferencesPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".playback-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (a App) preferences(args []string) error {
	p, err := loadPreferences()
	if err != nil {
		return err
	}
	if len(args) == 0 || (len(args) == 1 && args[0] == "show") {
		return a.providerJSON(p)
	}
	if args[0] != "set" {
		return errors.New("usage: aniloom preferences show|set --height N --audio TAG --subtitles TAG --manual-hls")
	}
	flags := a.flags("preferences set", "Usage: aniloom preferences set [options]")
	flags.IntVar(&p.Height, "height", p.Height, "preferred HLS resolution, 0 for Auto")
	flags.StringVar(&p.Audio, "audio", p.Audio, "preferred MPV audio language tag")
	flags.StringVar(&p.Subtitles, "subtitles", p.Subtitles, "preferred MPV subtitle language tag or off")
	flags.BoolVar(&p.Manual, "manual-hls", p.Manual, "show HLS playback choices in the TUI")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected preference arguments")
	}
	return savePreferences(p)
}

func (a App) preferenceScreen() error {
	p, err := loadPreferences()
	if err != nil {
		return err
	}
	for {
		labels := []string{fmt.Sprintf("%s: %s", tr("Resolution", "Resolução"), heightLabel(p.Height)),
			fmt.Sprintf("%s: %s", tr("Audio language", "Idioma do áudio"), p.Audio),
			fmt.Sprintf("%s: %s", tr("Subtitle language", "Idioma das legendas"), p.Subtitles),
			fmt.Sprintf("%s: %t", tr("Ask for HLS tracks", "Perguntar por faixas HLS"), p.Manual)}
		i, err := tui.PickLabels(labels, tui.PickOptions{Breadcrumb: "Playback Settings"})
		if err != nil {
			return err
		}
		switch i {
		case 0:
			input, err := providerInputDefault(tr("Preferred resolution (0 for Auto)", "Resolução preferida (0 para Auto)"), strconv.Itoa(p.Height))
			if err != nil {
				return err
			}
			if p.Height, err = strconv.Atoi(input); err != nil {
				return errors.New("resolution must be an integer")
			}
		case 1:
			p.Audio, err = providerInputDefault(tr("Audio language tag", "Código do idioma do áudio"), p.Audio)
		case 2:
			p.Subtitles, err = providerInputDefault(tr("Subtitle language tag or off", "Código do idioma da legenda ou off"), p.Subtitles)
		case 3:
			p.Manual = !p.Manual
		}
		if err != nil {
			return err
		}
		if err := savePreferences(p); err != nil {
			return err
		}
	}
}

func heightLabel(height int) string {
	if height == 0 {
		return tr("Auto", "Automático")
	}
	return fmt.Sprintf("%dp", height)
}

func (p *playbackPreferences) chooseHLS(available js.MediaChoices) (int, error) {
	if len(available.Heights) > 0 {
		labels := []string{heightLabel(0)}
		for _, h := range available.Heights {
			labels = append(labels, heightLabel(h))
		}
		i, err := tui.PickLabels(labels, tui.PickOptions{Breadcrumb: "Playback > Quality", InitialIndex: max(0, slices.Index(available.Heights, p.Height)+1)})
		if err != nil {
			return 0, err
		}
		p.Height = 0
		if i > 0 {
			p.Height = available.Heights[i-1]
		}
	}
	for _, entry := range []struct {
		languages  []string
		preference *string
		label      string
		off        bool
	}{{available.Audio, &p.Audio, "Playback > Audio", false}, {available.Subs, &p.Subtitles, "Playback > Subtitles", true}} {
		var langs []string
		for _, tag := range entry.languages {
			if languageTag.MatchString(tag) {
				langs = append(langs, tag)
			}
		}
		if len(langs) == 0 {
			continue
		}
		values := append([]string{""}, langs...)
		labels := append([]string{tr("Auto", "Automático")}, langs...)
		if entry.off {
			values = append(values, "off")
			labels = append(labels, tr("Off", "Desativadas"))
		}
		i, err := tui.PickLabels(labels, tui.PickOptions{Breadcrumb: entry.label, InitialIndex: max(0, slices.Index(values, *entry.preference))})
		if err != nil {
			return 0, err
		}
		*entry.preference = values[i]
	}
	return p.Height, nil
}

func (p playbackPreferences) mpvArgs() []string {
	var args []string
	if p.Audio != "" {
		args = append(args, "--alang="+p.Audio)
	}
	if p.Subtitles == "off" {
		args = append(args, "--sid=no")
	} else if p.Subtitles != "" {
		args = append(args, "--slang="+p.Subtitles)
	}
	return args
}
