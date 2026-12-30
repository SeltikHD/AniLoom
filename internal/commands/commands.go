package commands

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/SeltikHD/AniLoom/internal/player"
	"github.com/SeltikHD/AniLoom/internal/provider"
	"github.com/SeltikHD/AniLoom/internal/provider/builtin"
	providerjs "github.com/SeltikHD/AniLoom/internal/provider/js"
	"github.com/SeltikHD/AniLoom/internal/provider/stremio"
	"github.com/SeltikHD/AniLoom/internal/tracking"
	"github.com/SeltikHD/AniLoom/internal/tui"
)

const Usage = `AniLoom
Your anime. Your sources. Your terminal.

Usage
  aniloom                                    Open the terminal interface
  aniloom search [--provider ID] [--json] TITLE
  aniloom watch TITLE [--provider ID] [--episode N] [--dry-run]
  aniloom watch TITLE --provider ID [--list-streams | --stream N]
  aniloom history [--json] [--legacy]
  aniloom history mark ID watched|unwatched
  aniloom library refresh
  aniloom continue                           Resume compatible history
  aniloom providers list|info|add|remove|enable|disable|update|doctor
  aniloom preferences show|set
  aniloom anilist auth-url|login|logout|list|favorites|sync
  aniloom doctor [--json]                   Check providers and MPV
  aniloom --version
  aniloom --legacy-help                     Show upstream compatibility options
`

type App struct {
	registry     provider.Registry
	interactive  bool
	streamNumber int
	listStreams  bool
	builtins     provider.Registry
	out          io.Writer
	diagnostic   io.Writer
}

func New(out, diagnostic io.Writer) App {
	config, _ := os.UserConfigDir()
	associations := ""
	if config != "" {
		associations = filepath.Join(config, "aniloom", "library-associations")
	}
	return App{
		builtins: provider.NewRegistry(
			builtin.Local{Roots: libraryRoots(config), AssociationsDir: associations},
			builtin.NewAniList(),
			builtin.Crunchyroll{},
		),
		out: out, diagnostic: diagnostic,
	}
}

func (a App) Run(ctx context.Context, args []string) (bool, error) {
	if len(args) == 0 {
		return false, nil
	}
	var err error
	switch args[0] {
	case "search", "watch":
		a.registry = a.activeRegistry()
		err = a.query(ctx, args[0], args[1:])
	case "anilist":
		err = a.anilist(ctx, args[1:])
	case "preferences":
		err = a.preferences(args[1:])
	case "providers":
		err = a.providers(ctx, args[1:])
	case "doctor":
		err = a.doctor(ctx, args[1:], true)
	case "history":
		err = a.history(ctx, args[1:])
	case "continue":
		if len(args) != 1 {
			err = errors.New("continue takes no arguments")
		} else {
			err = a.continueLatest(ctx)
		}
	case "library":
		if len(args) != 2 || args[1] != "refresh" {
			err = errors.New("usage: aniloom library refresh")
		} else {
			err = a.refreshLibrary(ctx)
		}
	default:
		return false, nil
	}
	if errors.Is(err, flag.ErrHelp) {
		err = nil
	}
	return true, err
}

func (a App) flags(name, usage string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(a.diagnostic)
	flags.Usage = func() { fmt.Fprintln(a.diagnostic, usage); flags.PrintDefaults() }
	return flags
}

func (a App) query(ctx context.Context, verb string, args []string) error {
	flags := a.flags(verb, "Usage: aniloom "+verb+" [options] TITLE")
	id := flags.String("provider", "", "provider ID")
	asJSON := false
	episode := 0
	var season, language string
	dryRun := false
	if verb == "search" {
		flags.BoolVar(&asJSON, "json", false, "write machine-readable JSON")
	} else {
		flags.IntVar(&episode, "episode", 0, "episode number")
		flags.StringVar(&season, "season", "", "provider season ID")
		flags.StringVar(&language, "language", "", "provider language tag")
		flags.BoolVar(&dryRun, "dry-run", false, "print the resolved target without launching playback")
		flags.IntVar(&a.streamNumber, "stream", 0, "choose a numbered Stremio stream")
		flags.BoolVar(&a.listStreams, "list-streams", false, "list Stremio stream options as JSON without launching")
	}
	// Accept a quoted title first as well as the flag package's usual flags-first form.
	var title string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		title, args = args[0], args[1:]
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if title == "" && flags.NArg() == 1 {
		title = flags.Arg(0)
	} else if flags.NArg() > 0 {
		flags.Usage()
		return errors.New("supply one quoted title")
	}
	if strings.TrimSpace(title) == "" {
		return errors.New("supply a title")
	}
	var episodeSpecified bool
	flags.Visit(func(f *flag.Flag) { episodeSpecified = episodeSpecified || f.Name == "episode" })
	if episodeSpecified && episode < 1 {
		return errors.New("episode must be positive")
	}
	if a.streamNumber < 0 || (a.listStreams && a.streamNumber > 0) {
		return errors.New("choose either a positive stream number or --list-streams")
	}
	if *id == "" && strings.HasPrefix(strings.TrimSpace(title), "https://") {
		*id = "crunchyroll"
	}
	report, err := a.registry.Search(ctx, title, *id)
	a.searchWarnings(report)
	if verb == "search" {
		if asJSON {
			if encodeErr := json.NewEncoder(a.out).Encode(report); encodeErr != nil {
				return encodeErr
			}
		} else {
			for _, result := range report.Results {
				fmt.Fprintf(a.out, "%s\t%s\t%s\n", result.Provider, tui.SingleLine(result.Title), tui.SingleLine(result.URL))
			}
		}
		return err
	}
	if err != nil {
		return err
	}
	choice, err := a.selectPlayable(report.Results, title)
	if err != nil {
		return err
	}
	return a.watch(ctx, choice, provider.EpisodeQuery{SeasonID: season, Language: language}, episode, dryRun)
}

func (a App) searchWarnings(report provider.SearchReport) {
	for _, p := range a.registry.Providers() {
		id := p.Metadata().ID
		if warning, ok := report.Warnings[id]; ok {
			fmt.Fprintf(a.diagnostic, "%s: %s\n", id, tui.SingleLine(warning))
		}
	}
}

func (a App) selectPlayable(results []provider.Result, title string) (provider.Result, error) {
	var candidates, exact []provider.Result
	for _, result := range results {
		p, _ := a.registry.Find(result.Provider)
		if !slices.Contains(p.Metadata().Capabilities, provider.MetadataOnly) {
			candidates = append(candidates, result)
			if strings.EqualFold(strings.TrimSpace(title), result.Title) {
				exact = append(exact, result)
			}
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	if len(candidates) == 0 {
		return provider.Result{}, errors.New("no playable result; configure a local library or provide an official Crunchyroll URL")
	}
	return provider.Result{}, errors.New("multiple playable matches; choose a more specific title or use the terminal interface")
}

func (a App) watch(ctx context.Context, result provider.Result, query provider.EpisodeQuery, number int, dryRun bool) error {
	p, ok := a.registry.Find(result.Provider)
	if !ok {
		return fmt.Errorf("provider %q is unavailable", result.Provider)
	}
	ctxResolve, cancel := context.WithTimeout(ctx, provider.RequestTimeout)
	defer cancel()
	query.AnimeID = result.ID
	var episodeID string
	title := result.Title
	if result.Provider != "crunchyroll" {
		if number == 0 {
			number = 1
		}
		episodes, err := p.Episodes(ctxResolve, query)
		if err != nil {
			return err
		}
		for _, episode := range episodes {
			if episode.Number == number {
				episodeID = episode.ID
				break
			}
		}
		if episodeID == "" {
			return fmt.Errorf("episode %d is unavailable", number)
		}
	} else if number != 0 || query.SeasonID != "" || query.Language != "" {
		return errors.New("provide the official episode URL directly for browser playback")
	}
	return a.resolveAndPlay(ctx, ctxResolve, p, query, episodeID, title, number, -1, dryRun)
}

func (a App) resolveAndPlay(ctx, resolution context.Context, p provider.Provider, query provider.EpisodeQuery, episodeID, title string, number, resume int, dryRun bool) error {
	var playback provider.Playback
	var err error
	prefs := playbackPreferences{}
	loaded, prefErr := loadPreferences()
	if prefErr == nil {
		prefs = loaded
	}
	if addon, ok := p.(*stremio.Addon); ok {
		playback, err = a.selectStream(resolution, addon, query, episodeID, prefs.Height)
		if a.listStreams {
			return err
		}
	} else {
		if a.listStreams || a.streamNumber > 0 {
			return errors.New("stream selection applies to Stremio addons")
		}
		playback, err = p.Resolve(resolution, query, episodeID)
	}
	if err != nil {
		return err
	}
	expected := map[provider.PlaybackType]provider.Capability{
		provider.LocalFile:        provider.LocalMedia,
		provider.AuthorizedStream: provider.DirectStream,
		provider.ExternalURL:      provider.BrowserPlayback,
	}
	if capability, ok := expected[playback.Type]; !ok || !slices.Contains(p.Metadata().Capabilities, capability) {
		return fmt.Errorf("provider %q returned an undeclared playback type", p.Metadata().ID)
	}
	if prefErr != nil && !dryRun && playback.Type != provider.ExternalURL {
		return prefErr
	}
	relayErrors := make(chan error, 1)
	options := providerjs.MediaOptions{Height: prefs.Height, OnError: func(err error) {
		select {
		case relayErrors <- err:
		default:
		}
	}}
	if a.interactive && prefs.Manual {
		options.Choose = prefs.chooseHLS
	}
	if playback.Type == provider.AuthorizedStream && !dryRun {
		external, ok := p.(interface {
			GuardStream(context.Context, string, providerjs.MediaOptions) (string, func(), error)
		})
		if !ok {
			return errors.New("native stream requires an approved media relay")
		}
		target, closeProxy, err := external.GuardStream(ctx, playback.Target, options)
		if err != nil {
			return err
		}
		defer closeProxy()
		playback.Target = target
	} else if external, ok := p.(interface {
		CheckBrowserTarget(context.Context, string) error
	}); ok && !dryRun && playback.Type == provider.ExternalURL {
		check, cancel := context.WithTimeout(ctx, provider.RequestTimeout)
		defer cancel()
		if err := external.CheckBrowserTarget(check, playback.Target); err != nil {
			return err
		}
	}
	entry := tracking.Watching{Provider: p.Metadata().ID, AnimeID: query.AnimeID, SeasonID: query.SeasonID, Language: query.Language, EpisodeID: episodeID, Title: title, Episode: number}
	if resume < 0 && !dryRun && tracking.IsCgoEnabled && playback.Type != provider.ExternalURL {
		rows, _ := tracking.WatchingHistory(ctx, -1)
		for _, row := range rows {
			if sameEpisode(row, entry) && row.State == "in-progress" {
				resume = row.Position
				break
			}
		}
	}
	err = a.play(ctx, playback, dryRun, entry, resume, prefs)
	if err != nil {
		select {
		case issue := <-relayErrors:
			return fmt.Errorf("guarded media: %w", issue)
		default:
		}
	}
	return err
}

func (a App) history(ctx context.Context, args []string) error {
	if len(args) == 3 && args[0] == "mark" {
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil || id < 1 {
			return errors.New("usage: aniloom history mark ID watched|unwatched")
		}
		defer tracking.CloseGlobalTracker()
		return tracking.MarkWatching(ctx, id, args[2])
	}
	flags := a.flags("history", "Usage: aniloom history [--json] [--legacy] | history mark ID watched|unwatched")
	var legacy bool
	flags.BoolVar(&legacy, "legacy", false, "read upstream-format history")
	asJSON := flags.Bool("json", false, "write machine-readable JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("history accepts only --json and --legacy")
	}
	if !tracking.IsCgoEnabled {
		return errors.New("SQLite history requires a CGO-enabled build")
	}
	defer tracking.CloseGlobalTracker()
	if !legacy {
		rows, err := tracking.WatchingHistory(ctx, -1)
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(a.out).Encode(rows)
		}
		for _, row := range rows {
			fmt.Fprintf(a.out, "%d\t%s\tepisode %d\t%s\t%d/%ds\n", row.ID, tui.SingleLine(row.Title), row.Episode, row.State, row.Position, row.Duration)
		}
		return nil
	}
	rows, err := tracking.ContinueEntries()
	if err != nil {
		return err
	}
	if *asJSON {
		if rows == nil {
			rows = []tracking.Anime{}
		}
		return json.NewEncoder(a.out).Encode(rows)
	}
	for _, row := range rows {
		fmt.Fprintf(a.out, "%s\tepisode %d\t%d/%ds\n", tui.SingleLine(row.AnimeTitle), row.EpisodeNumber, row.PlaybackTime, row.Duration)
	}
	return nil
}

func (a App) doctor(ctx context.Context, args []string, playerCheck bool) error {
	flags := a.flags("doctor", "Usage: aniloom doctor [--json]")
	asJSON := flags.Bool("json", false, "write machine-readable JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("doctor accepts only --json")
	}
	report, err := a.providerChecks(ctx)
	if playerCheck {
		status := "available"
		if _, mpvErr := player.LocalVideoCommand("probe"); mpvErr != nil {
			status = "unavailable: install MPV and add it to PATH"
		}
		report = append(report, check{"mpv", status})
	}
	if *asJSON {
		return errors.Join(err, json.NewEncoder(a.out).Encode(report))
	}
	for _, item := range report {
		fmt.Fprintf(a.out, "%s\t%s\n", item.ID, tui.SingleLine(item.Status))
	}
	return err
}
