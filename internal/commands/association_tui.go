package commands

import (
	"context"
	"errors"
	"fmt"

	"github.com/SeltikHD/AniLoom/internal/provider"
	"github.com/SeltikHD/AniLoom/internal/provider/builtin"
	"github.com/SeltikHD/AniLoom/internal/tui"
)

func (a App) localActions(ctx context.Context, local builtin.Local, title provider.Anime) error {
	opts := tui.PickOptions{Breadcrumb: "Local Library > Details", Context: tui.SingleLine(title.Title)}
	for {
		current, err := local.Details(ctx, title.ID)
		if err != nil {
			return err
		}
		items := []string{tr("Choose episode", "Escolher episódio"), tr("Link or change AniList entry", "Vincular ou trocar registro do AniList")}
		if current.AniListID > 0 {
			items = append(items, tr("Remove AniList link", "Remover vínculo com o AniList"))
			opts.Context = fmt.Sprintf("%s · AniList %d", tui.SingleLine(title.Title), current.AniListID)
		} else {
			opts.Context = tui.SingleLine(title.Title)
		}
		i, err := tui.PickLabels(items, opts)
		if err != nil || i == 0 {
			return err
		}
		if i == 2 {
			if err := local.SetAssociation(ctx, title.ID, provider.Anime{}); err != nil {
				return err
			}
			continue
		}
		if err := a.chooseAssociation(ctx, local, title); err != nil && !errors.Is(err, tui.ErrPickBack) {
			return err
		}
	}
}

func (a App) chooseAssociation(ctx context.Context, local builtin.Local, title provider.Anime) error {
	query, err := providerInputDefault(tr("Search AniList for this local title", "Buscar este título local no AniList"), title.Title)
	if err != nil || query == "" {
		return err
	}
	lookup, cancel := context.WithTimeout(ctx, provider.RequestTimeout)
	defer cancel()
	p, _ := a.builtins.Find("anilist")
	type outcome struct {
		rows []provider.Anime
		err  error
	}
	done := make(chan outcome, 1)
	if err := tui.RunLoading(tr("Searching AniList…", "Buscando no AniList…"), func() {
		rows, err := p.Search(lookup, query)
		done <- outcome{rows, err}
	}); err != nil {
		return err
	}
	var result outcome
	select {
	case result = <-done:
	default:
		return tui.ErrPickCancelled
	}
	if result.err != nil {
		return result.err
	}
	if len(result.rows) == 0 {
		return errors.New(tr("No AniList matches", "Nenhum resultado no AniList"))
	}
	items := make([]tui.PickItem, 0, len(result.rows))
	for _, row := range result.rows {
		items = append(items, tui.PickItem{Label: tui.SingleLine(row.Title), Details: fmt.Sprintf("%s · %d · %d ep · ID %d", tui.SingleLine(row.Format), row.Year, row.EpisodeCount, row.AniListID)})
	}
	chosen, err := tui.Pick(items, tui.PickOptions{Breadcrumb: "Local Library > AniList", Action: tr("link", "vincular")})
	if err != nil {
		return err
	}
	return local.SetAssociation(ctx, title.ID, result.rows[chosen])
}
