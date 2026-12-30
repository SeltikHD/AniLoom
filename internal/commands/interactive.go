package commands

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"aniloom.local/aniloom/internal/provider"
	"aniloom.local/aniloom/internal/tracking"
	"aniloom.local/aniloom/internal/tui"
)

func (a App) Interactive(ctx context.Context, query string) error {
	if !tui.HasTerminal() {
		return errors.New("an interactive terminal is required; use aniloom search or aniloom --help")
	}
	defer tracking.CloseGlobalTracker()
	var notice string
	for ctx.Err() == nil {
		recent, _ := tracking.RecentSearches(5)
		items := make([]tui.HomeRecentSearch, 0, len(recent))
		for _, entry := range recent {
			items = append(items, tui.HomeRecentSearch{Query: entry.Query, Count: entry.ResultCount})
		}
		home, err := tui.SearchHome(tui.SearchHomeOptions{
			Query: query, DiscoveryOnly: true, SourcesLine: "Your anime. Your sources. Your terminal.",
			Notice: notice, Recent: items,
		})
		if errors.Is(err, tui.ErrSearchHomeCancelled) {
			return nil
		}
		if err != nil {
			return err
		}
		query = home.Query
		id := ""
		if strings.HasPrefix(query, "https://") {
			id = "crunchyroll"
		}
		search, cancel := context.WithCancel(ctx)
		type outcome struct {
			report provider.SearchReport
			err    error
		}
		done := make(chan outcome, 1)
		loadingErr := tui.RunLoading(tui.InterfaceText("Searching providers…", "Buscando nos provedores…"), func() {
			report, err := a.registry.Search(search, query, id)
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
	items := make([]tui.PickItem, 0, len(report.Results))
	for _, result := range report.Results {
		p, _ := a.registry.Find(result.Provider)
		items = append(items, tui.PickItem{Label: tui.SingleLine(result.Title), Details: p.Metadata().Name})
	}
	options := tui.PickOptions{Breadcrumb: "Search > Results", ItemSingular: "title", ItemPlural: "titles"}
	if len(report.Warnings) > 0 {
		options.Context = fmt.Sprintf(tui.InterfaceText("Unavailable providers: %d", "Provedores indisponíveis: %d"), len(report.Warnings))
	}
	for ctx.Err() == nil {
		index, err := tui.Pick(items, options)
		if err != nil {
			return err
		}
		options.InitialIndex = index
		if err := a.openResult(ctx, report.Results[index]); !errors.Is(err, tui.ErrPickBack) {
			return err
		}
	}
	return ctx.Err()
}

func (a App) openResult(ctx context.Context, result provider.Result) error {
	p, _ := a.registry.Find(result.Provider)
	caps := p.Metadata().Capabilities
	opts := tui.PickOptions{Breadcrumb: "Search > Details", Context: tui.SingleLine(result.Title)}
	if slices.Contains(caps, provider.MetadataOnly) {
		rows := []tui.PickItem{{Label: tui.InterfaceText("Return to search results", "Voltar aos resultados"), Details: result.Format}}
		var links []string
		crunchyroll, ok := a.registry.Find("crunchyroll")
		if ok {
			for _, link := range result.OfficialLinks {
				// The service adapter checks the origin and the URL shape.
				if _, err := crunchyroll.Details(ctx, link); err == nil {
					links = append(links, link)
					rows = append(rows, tui.PickItem{Label: tui.InterfaceText("Open in Crunchyroll", "Abrir no Crunchyroll"), Details: tui.InterfaceText("Browser", "Navegador")})
				}
			}
		}
		opts.Panel = &tui.PickPanel{
			Label: "AniList", Title: tui.SingleLine(result.Title),
			Lines: []string{result.Format, fmt.Sprintf(tui.InterfaceText("Episodes: %d", "Episódios: %d"), result.EpisodeCount), result.URL},
		}
		choice, err := tui.Pick(rows, opts)
		if err != nil {
			return err
		}
		if choice == 0 {
			return tui.ErrPickBack
		}
		result.Provider, result.ID = "crunchyroll", links[choice-1]
		return a.watch(ctx, result, 0, false)
	}
	if slices.Contains(caps, provider.BrowserPlayback) {
		if _, err := tui.Pick([]tui.PickItem{{Label: tui.InterfaceText("Open in browser", "Abrir no navegador"), Details: p.Metadata().Name}}, opts); err != nil {
			return err
		}
		return a.watch(ctx, result, 0, false)
	}

	query := provider.EpisodeQuery{AnimeID: result.ID}
	request, cancel := context.WithTimeout(ctx, provider.RequestTimeout)
	episodes, err := p.Episodes(request, query)
	cancel()
	if err != nil {
		return err
	}
	rows := make([]tui.PickItem, 0, len(episodes))
	for _, episode := range episodes {
		rows = append(rows, tui.PickItem{Episode: episode.Number, Label: tui.SingleLine(episode.Title)})
	}
	opts.Breadcrumb = "Search > Episodes"
	opts.Action = "play"
	index, err := tui.Pick(rows, opts)
	if err != nil {
		return err
	}
	request, cancel = context.WithTimeout(ctx, provider.RequestTimeout)
	defer cancel()
	return a.resolveAndPlay(ctx, request, p, query, episodes[index].ID, false)
}
