package commands

import (
	"context"
	"errors"
	"fmt"

	"github.com/SeltikHD/AniLoom/internal/provider"
	"github.com/SeltikHD/AniLoom/internal/tracking"
)

func sameEpisode(a, b tracking.Watching) bool {
	return a.Provider == b.Provider && a.AnimeID == b.AnimeID && a.EpisodeID == b.EpisodeID &&
		a.SeasonID == b.SeasonID && a.Language == b.Language
}

func (a App) continueLatest(ctx context.Context) error {
	defer tracking.CloseGlobalTracker()
	rows, err := tracking.WatchingHistory(ctx, -1)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.State != "watched" {
			return a.resume(ctx, row, row.Position)
		}
	}
	return errors.New("no unfinished episode in history")
}

func (a App) resume(ctx context.Context, row tracking.Watching, position int) error {
	p, ok := a.activeRegistry().Find(row.Provider)
	if !ok {
		return fmt.Errorf("provider %q is disabled or unavailable", row.Provider)
	}
	resolve, cancel := context.WithTimeout(ctx, provider.RequestTimeout)
	defer cancel()
	query := provider.EpisodeQuery{AnimeID: row.AnimeID, SeasonID: row.SeasonID, Language: row.Language}
	return a.resolveAndPlay(ctx, resolve, p, query, row.EpisodeID, row.Title, row.Episode, position, false)
}

func (a App) refreshLibrary(ctx context.Context) error {
	p, _ := a.builtins.Find("local")
	ctx, cancel := context.WithTimeout(ctx, provider.RequestTimeout)
	defer cancel()
	rows, err := p.Search(ctx, "")
	fmt.Fprintf(a.out, "%d local titles found\n", len(rows))
	return err
}
