package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/SeltikHD/AniLoom/internal/provider"
	"github.com/SeltikHD/AniLoom/internal/provider/stremio"
	"github.com/SeltikHD/AniLoom/internal/tui"
)

func preferredStream(rows []stremio.Stream, height int) int {
	first, best := -1, -1
	for i, row := range rows {
		if row.Unavailable != "" {
			continue
		}
		if first < 0 {
			first = i
		}
		if height == 0 || row.Height == 0 {
			continue
		}
		if best < 0 || (row.Height <= height && (rows[best].Height > height || row.Height > rows[best].Height)) ||
			(row.Height > height && rows[best].Height > height && row.Height < rows[best].Height) {
			best = i
		}
	}
	if best >= 0 {
		return best
	}
	return first
}

func (a App) selectStream(ctx context.Context, p *stremio.Addon, q provider.EpisodeQuery, ep string, height int) (provider.Playback, error) {
	var rows []stremio.Stream
	fetch := func(ctx context.Context) error {
		var err error
		rows, err = p.Streams(ctx, q, ep)
		return err
	}
	var err error
	if a.interactive {
		err = runSetupWork(ctx, tr("Finding streams…", "Buscando transmissões…"), fetch)
	} else {
		err = fetch(ctx)
	}
	if err != nil {
		return provider.Playback{}, err
	}
	if a.listStreams {
		return provider.Playback{}, a.providerJSON(rows)
	}
	if a.streamNumber > 0 {
		for _, row := range rows {
			if row.Number != a.streamNumber {
				continue
			}
			if row.Unavailable != "" {
				return provider.Playback{}, errors.New(row.Unavailable)
			}
			return row.Playback, nil
		}
		return provider.Playback{}, errors.New("stream number is unavailable")
	}
	preferred := preferredStream(rows, height)
	if preferred < 0 {
		return provider.Playback{}, errors.New("addon returned no compatible streams on approved origins")
	}
	if !a.interactive || len(rows) < 2 {
		return rows[preferred].Playback, nil
	}
	items := make([]tui.PickItem, 0, len(rows))
	for _, row := range rows {
		label := tui.SingleLine(strings.TrimSpace(row.Name))
		if label == "" {
			label = fmt.Sprintf(tr("Stream %d", "Transmissão %d"), row.Number)
		}
		details := string(row.Type)
		if row.Unavailable != "" {
			details = tr("Unavailable", "Indisponível") + " · " + row.Unavailable
		}
		if row.Description != "" {
			details += " · " + tui.SingleLine(row.Description)
		}
		items = append(items, tui.PickItem{Label: label, Details: details})
	}
	opts := tui.PickOptions{Breadcrumb: "Playback > Streams", Context: tui.SingleLine(p.Metadata().Name), InitialIndex: preferred}
	for {
		i, err := tui.Pick(items, opts)
		if err != nil {
			return provider.Playback{}, err
		}
		if rows[i].Unavailable == "" {
			return rows[i].Playback, nil
		}
		opts.InitialIndex, opts.Notice = i, rows[i].Unavailable
	}
}
