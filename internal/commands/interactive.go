package commands

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SeltikHD/AniLoom/internal/favorites"
	"github.com/SeltikHD/AniLoom/internal/provider"
	"github.com/SeltikHD/AniLoom/internal/provider/builtin"
	"github.com/SeltikHD/AniLoom/internal/tracking"
	"github.com/SeltikHD/AniLoom/internal/tui"
)

func (a App) Interactive(ctx context.Context, query string) error {
	a.interactive = true
	if !tui.HasTerminal() {
		return errors.New("an interactive terminal is required; use aniloom search or aniloom --help")
	}
	defer tracking.CloseGlobalTracker()
	notice := ""
	if local, _ := a.builtins.Find("local"); len(local.(builtin.Local).Roots) == 0 {
		notice = tr("Search for anime, or press F5 to configure playback.", "Busque animes ou pressione F5 para configurar a reprodução.")
	}
	for ctx.Err() == nil {
		recent, _ := tracking.RecentSearches(5)
		items := make([]tui.HomeRecentSearch, 0, len(recent))
		for _, entry := range recent {
			items = append(items, tui.HomeRecentSearch{Query: entry.Query, Count: entry.ResultCount})
		}
		var continuing []tui.HomeContinueEntry
		watching, _ := tracking.WatchingHistory(ctx, 15)
		for _, row := range watching {
			if row.State == "watched" {
				continue
			}
			continuing = append(continuing, tui.HomeContinueEntry{Key: strconv.FormatInt(row.ID, 10),
				AnimeTitle: tui.SingleLine(row.Title), EpisodeNum: row.Episode, Position: row.Position,
				Duration: row.Duration, Source: row.Provider, UpdatedAt: time.UnixMilli(row.Updated)})
		}
		saved, _ := favorites.Default().List()
		favRows := make([]tui.HomeFavorite, 0, len(saved))
		for _, entry := range saved {
			favRows = append(favRows, tui.HomeFavorite{Key: entry.Key, Title: entry.Title, Year: entry.Year, Media: entry.Media, Source: entry.Source})
		}
		home, err := tui.SearchHome(tui.SearchHomeOptions{
			Query: query, DiscoveryOnly: true, SourcesLine: "Your anime. Your sources. Your terminal.",
			Notice: notice, Recent: items, Continue: continuing, Favorites: favRows, DeleteFavorite: favorites.Default().Remove,
		})
		if errors.Is(err, tui.ErrSearchHomeCancelled) {
			return nil
		}
		if err != nil {
			return err
		}
		query = home.Query
		if home.HasEntry {
			for _, row := range watching {
				if strconv.FormatInt(row.ID, 10) != home.Entry.Key {
					continue
				}
				a.registry = a.activeRegistry()
				position := row.Position
				if home.Action == tui.HomeFromStart {
					position = 0
				}
				var err error
				if home.Action == tui.HomeEpisodes {
					if _, ok := a.registry.Find(row.Provider); ok {
						err = a.openResult(ctx, provider.Result{Provider: row.Provider, Anime: provider.Anime{ID: row.AnimeID, Title: row.Title}})
					} else {
						err = fmt.Errorf("provider %q is unavailable", row.Provider)
					}
				} else {
					err = a.resume(ctx, row, position)
				}
				if errors.Is(err, tui.ErrPickCancelled) {
					return nil
				}
				notice = providerNotice(err)
				break
			}
			continue
		}
		if home.Action == tui.HomeSetup {
			browse, err := a.setup(ctx)
			if errors.Is(err, tui.ErrPickCancelled) {
				return nil
			}
			notice = providerNotice(err)
			if !browse {
				continue
			}
			query = "local:"
		}
		if home.Action == tui.HomeSettings {
			err := a.preferenceScreen()
			if errors.Is(err, tui.ErrPickCancelled) {
				return nil
			}
			notice = providerNotice(err)
			continue
		}
		if home.Action == tui.HomeProviders {
			err := a.manageProviders(ctx)
			if errors.Is(err, tui.ErrPickCancelled) {
				return nil
			}
			if err != nil && !errors.Is(err, tui.ErrPickBack) {
				notice = err.Error()
			}
			continue
		}
		a.registry = a.activeRegistry()
		id := ""
		title := query
		if local, ok := strings.CutPrefix(query, "local:"); ok {
			id, title = "local", strings.TrimSpace(local)
		} else if strings.HasPrefix(query, "https://") {
			id = "crunchyroll"
		}
		search, cancel := context.WithCancel(ctx)
		type outcome struct {
			report provider.SearchReport
			err    error
		}
		done := make(chan outcome, 1)
		loadingErr := tui.RunLoading(tui.InterfaceText("Searching providers…", "Buscando nos provedores…"), func() {
			if id == "local" && title == "" {
				local, _ := a.registry.Find("local")
				rows, err := local.Search(search, "")
				report := provider.SearchReport{}
				for _, row := range rows {
					report.Results = append(report.Results, provider.Result{Provider: "local", Anime: row})
				}
				done <- outcome{report, err}
				return
			}
			report, err := a.registry.Search(search, title, id)
			done <- outcome{report, err}
		})
		cancel()
		if loadingErr != nil {
			return loadingErr
		}
		select {
		case result := <-done:
			err := a.showResults(ctx, query, result.report, result.err)
			switch {
			case errors.Is(err, tui.ErrPickCancelled):
				return nil
			case err == nil, errors.Is(err, tui.ErrPickBack):
				notice = ""
			default:
				notice = err.Error()
			}
		default:
			return nil
		}
	}
	return ctx.Err()
}

func (a App) showResults(ctx context.Context, query string, report provider.SearchReport, searchErr error) error {
	if len(report.Results) == 0 {
		if strings.TrimSpace(query) == "local:" && searchErr == nil {
			return errors.New(tr("No videos in the configured folders. Press F5 to review Local Library.", "Sem vídeos nas pastas configuradas. Use F5 para revisar a biblioteca local."))
		}
		if searchErr != nil {
			for _, p := range a.registry.Providers() {
				if warning := report.Warnings[p.Metadata().ID]; warning != "" {
					return fmt.Errorf("%s: %s", p.Metadata().Name, warning)
				}
			}
			return searchErr
		}
		if len(report.Warnings) > 0 {
			return errors.New(tui.InterfaceText("No matches from available providers. Run aniloom doctor to check the others.", "Nenhum resultado nos provedores disponíveis. Use aniloom doctor para verificar os demais."))
		}
		return errors.New(tui.InterfaceText("No titles found.", "Nenhum título encontrado."))
	}
	_ = tracking.RecordSearch(query, len(report.Results))
	groups := provider.GroupResults(report.Results)
	items := make([]tui.PickItem, 0, len(groups))
	for _, group := range groups {
		p, _ := a.registry.Find(group[0].Provider)
		details := p.Metadata().Name
		if len(group) > 1 {
			details = fmt.Sprintf(tr("%d sources", "%d fontes"), len(group))
		}
		items = append(items, tui.PickItem{Label: tui.SingleLine(group[0].Title), Details: tui.SingleLine(details)})
	}
	options := tui.PickOptions{Breadcrumb: "Search > Results", ItemSingular: "title", ItemPlural: "titles",
		Actions: []tui.PickAction{{Key: "ctrl+f", Label: tr("Toggle favorite", "Alternar favorito"), Hint: tr("favorite", "favorito")}}}
	if len(report.Warnings) > 0 {
		options.Context = fmt.Sprintf(tui.InterfaceText("Unavailable providers: %d", "Provedores indisponíveis: %d"), len(report.Warnings))
	}
	for ctx.Err() == nil {
		index, action, err := tui.PickActioned(items, options)
		if err != nil {
			return err
		}
		options.InitialIndex = index
		if action == "ctrl+f" && index >= 0 && index < len(groups) {
			title := groups[index][0]
			year := ""
			if title.Year > 0 {
				year = strconv.Itoa(title.Year)
			}
			on, err := favorites.Default().Toggle(favorites.Entry{Key: tui.FavoriteTitleKey(title.Title), Title: title.Title, Year: year, Media: title.Format, Source: title.Provider})
			switch {
			case err != nil:
				options.Notice = err.Error()
			case on:
				options.Notice = tr("Added to favorites", "Adicionado aos favoritos")
			default:
				options.Notice = tr("Removed from favorites", "Removido dos favoritos")
			}
			continue
		}
		if index < 0 || index >= len(groups) {
			return tui.ErrPickBack
		}
		if err := a.openGroup(ctx, groups[index]); !errors.Is(err, tui.ErrPickBack) {
			return err
		}
	}
	return ctx.Err()
}

func (a App) openResult(ctx context.Context, result provider.Result) error {
	p, ok := a.registry.Find(result.Provider)
	if !ok {
		return fmt.Errorf("provider %q is unavailable", result.Provider)
	}
	// Fetch details where available. Search summaries remain useful during outages.
	request, cancel := context.WithTimeout(ctx, provider.RequestTimeout)
	if details, err := p.Details(request, result.ID); err == nil {
		result.Anime = details
	}
	cancel()
	caps := p.Metadata().Capabilities
	opts := tui.PickOptions{Breadcrumb: "Search > Details", Context: tui.SingleLine(result.Title)}
	if slices.Contains(caps, provider.MetadataOnly) {
		rows := []tui.PickItem{{Label: tui.InterfaceText("Return to search results", "Voltar aos resultados"), Details: result.Format}}
		var links []string
		crunchyroll, ok := a.registry.Find("crunchyroll")
		if ok && result.Provider == "anilist" {
			for _, link := range result.OfficialLinks {
				// The service adapter checks the origin and the URL shape.
				if _, err := crunchyroll.Details(ctx, link); err == nil {
					links = append(links, link)
					label := tr("Open in Crunchyroll", "Abrir no Crunchyroll")
					if title := result.OfficialEpisodeTitles[link]; title != "" {
						label = tui.SingleLine(title)
					}
					rows = append(rows, tui.PickItem{Label: label, Details: linkLabel(link)})
				}
			}
		}
		opts.Panel = &tui.PickPanel{
			Label: p.Metadata().Name, Title: tui.SingleLine(result.Title),
			Lines: []string{result.Format, fmt.Sprintf(tui.InterfaceText("Episodes: %d", "Episódios: %d"), result.EpisodeCount), result.URL},
		}
		if result.Year > 0 {
			opts.Panel.Lines = append(opts.Panel.Lines, strconv.Itoa(result.Year))
		}
		if len(result.AlternativeTitles) > 0 {
			opts.Panel.Lines = append(opts.Panel.Lines, tui.SingleLine(strings.Join(result.AlternativeTitles, " · ")))
		}
		for _, line := range synopsisLines(result.Synopsis) {
			opts.Panel.Lines = append(opts.Panel.Lines, line)
		}
		discovery := ok && result.Provider == "anilist"
		if discovery {
			rows = append(rows, tui.PickItem{Label: tr("Open Crunchyroll search", "Abrir busca do Crunchyroll"),
				Details: tr("Availability unknown", "Disponibilidade desconhecida")})
		}
		choice, err := tui.Pick(rows, opts)
		if err != nil {
			return err
		}
		if choice == 0 {
			return tui.ErrPickBack
		}
		if discovery && choice == len(rows)-1 {
			return a.play(ctx, provider.Playback{Type: provider.ExternalURL, Target: "https://www.crunchyroll.com/search"},
				false, tracking.Watching{}, 0, playbackPreferences{})
		}
		result.Provider, result.ID = "crunchyroll", links[choice-1]
		return a.watch(ctx, result, provider.EpisodeQuery{}, 0, false)
	}
	if result.Provider == "crunchyroll" {
		if _, err := tui.Pick([]tui.PickItem{{Label: tui.InterfaceText("Open in browser", "Abrir no navegador"), Details: linkLabel(result.ID)}}, opts); err != nil {
			return err
		}
		return a.watch(ctx, result, provider.EpisodeQuery{}, 0, false)
	}

	if local, ok := p.(builtin.Local); ok {
		if err := a.localActions(ctx, local, result.Anime); err != nil {
			return err
		}
	}
	query := provider.EpisodeQuery{AnimeID: result.ID}
	languages := p.Metadata().Languages
	if seasonal, ok := p.(provider.SeasonProvider); ok && slices.Contains(caps, provider.Seasons) {
		request, cancel := context.WithTimeout(ctx, provider.RequestTimeout)
		seasons, err := seasonal.Seasons(request, result.ID)
		cancel()
		if err != nil {
			return err
		}
		if len(seasons) > 0 {
			var labels []string
			for _, season := range seasons {
				labels = append(labels, tui.SingleLine(season.Title))
			}
			index, err := tui.PickLabels(labels, tui.PickOptions{Breadcrumb: "Search > Seasons", Context: opts.Context})
			if err != nil {
				return err
			}
			query.SeasonID = seasons[index].ID
			if len(seasons[index].Languages) > 0 {
				languages = seasons[index].Languages
			}
		}
	}
	if len(languages) > 0 && slices.Contains(caps, provider.LanguageSelection) {
		index, err := tui.PickLabels(languages, tui.PickOptions{Breadcrumb: "Search > Language", Context: opts.Context})
		if err != nil {
			return err
		}
		query.Language = languages[index]
	}
	request, cancel = context.WithTimeout(ctx, provider.RequestTimeout)
	episodes, err := p.Episodes(request, query)
	cancel()
	if err != nil {
		return err
	}
	rows := make([]tui.PickItem, 0, len(episodes))
	saved, _ := tracking.WatchingHistory(ctx, -1)
	indexed := make(map[string]tracking.Watching)
	for _, row := range saved {
		if row.Provider == result.Provider && row.AnimeID == query.AnimeID && row.SeasonID == query.SeasonID && row.Language == query.Language {
			indexed[row.EpisodeID] = row
		}
	}
	var latest int64
	for _, episode := range episodes {
		item := tui.PickItem{Episode: episode.Number, Label: tui.SingleLine(episode.Title)}
		if item.Label == "" {
			item.Label = fmt.Sprintf(tr("Episode %d", "Episódio %d"), episode.Number)
		}
		switch row := indexed[episode.ID]; row.State {
		case "watched":
			item.Status = tui.PickWatched
		case "in-progress":
			item.Status = tui.PickInProgress
			item.Note = fmt.Sprintf(tr("Resume %d:%02d", "Retomar %d:%02d"), row.Position/60, row.Position%60)
			if row.Updated > latest {
				latest, opts.InitialIndex = row.Updated, len(rows)
			}
		}
		rows = append(rows, item)
	}
	opts.Breadcrumb = "Search > Episodes"
	opts.Action = "play"
	if slices.Contains(caps, provider.BrowserPlayback) && !slices.Contains(caps, provider.DirectStream) {
		opts.Action = tr("open in browser", "abrir no navegador")
	}
	index, err := tui.Pick(rows, opts)
	if err != nil {
		return err
	}
	request, cancel = context.WithTimeout(ctx, provider.RequestTimeout)
	defer cancel()
	return a.resolveAndPlay(ctx, request, p, query, episodes[index].ID, result.Title, episodes[index].Number, -1, false)
}

func (a App) openGroup(ctx context.Context, group []provider.Result) error {
	if len(group) == 1 {
		return a.openResult(ctx, group[0])
	}
	rows := make([]tui.PickItem, 0, len(group))
	for _, result := range group {
		p, _ := a.registry.Find(result.Provider)
		m := p.Metadata()
		var capabilities []string
		for _, cap := range m.Capabilities {
			capabilities = append(capabilities, string(cap))
		}
		details := strings.Join(capabilities, ", ")
		if len(m.Languages) > 0 {
			details += " · " + strings.Join(m.Languages, ", ")
		}
		if result.EpisodeCount > 0 {
			details += fmt.Sprintf(tr(" · %d episodes", " · %d episódios"), result.EpisodeCount)
		}
		rows = append(rows, tui.PickItem{Label: tui.SingleLine(m.Name), Details: tui.SingleLine(details)})
	}
	index, err := tui.Pick(rows, tui.PickOptions{Breadcrumb: "Search > Providers", Context: tui.SingleLine(group[0].Title)})
	if err != nil {
		return err
	}
	return a.openResult(ctx, group[index])
}

func linkLabel(link string) string {
	if strings.Contains(link, "/watch/") {
		return tr("Official episode link", "Link oficial do episódio")
	}
	return tr("Official series page", "Página oficial da série")
}

func synopsisLines(text string) []string {
	var lines []string
	var current string
	for _, word := range strings.Fields(tui.SingleLine(text)) {
		if current != "" && len([]rune(current))+len([]rune(word)) > 58 {
			lines = append(lines, current)
			current = ""
			if len(lines) == 3 {
				lines[2] += "…"
				return lines
			}
		}
		if current != "" {
			current += " "
		}
		current += word
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}
