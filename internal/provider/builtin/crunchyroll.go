package builtin

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/SeltikHD/AniLoom/internal/provider"
)

type Crunchyroll struct{}

func (Crunchyroll) Metadata() provider.Metadata {
	return provider.Metadata{ID: "crunchyroll", Name: "Crunchyroll", Capabilities: []provider.Capability{provider.BrowserPlayback}}
}

var crunchyrollPath = regexp.MustCompile(`^/(?:[a-z]{2}(?:-[a-zA-Z]{2})?/)?(?:series|watch)/[A-Za-z0-9]+(?:/[A-Za-z0-9_-]+)?/?$`)

func crunchyrollTitle(raw string) (provider.Anime, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || (u.Host != "www.crunchyroll.com" && u.Host != "crunchyroll.com") ||
		u.User != nil || !crunchyrollPath.MatchString(u.EscapedPath()) {
		return provider.Anime{}, errors.New("provide an official HTTPS Crunchyroll series or episode URL")
	}
	u.Host = "www.crunchyroll.com"
	u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = "", "", "", false
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	title := "Crunchyroll"
	kind := "series"
	for i, part := range parts {
		if part != "series" && part != "watch" {
			continue
		}
		if part == "watch" {
			kind = "episode"
		}
		if i+2 < len(parts) {
			title = strings.ReplaceAll(parts[i+2], "-", " ")
		}
		break
	}
	return provider.Anime{ID: u.String(), Title: title, URL: u.String(), LinkKind: kind}, nil
}

func (Crunchyroll) Search(ctx context.Context, query string) ([]provider.Anime, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(strings.TrimSpace(query), "https://") {
		return nil, nil
	}
	title, err := crunchyrollTitle(query)
	if err != nil {
		return nil, err
	}
	return []provider.Anime{title}, nil
}

func (Crunchyroll) Details(ctx context.Context, id string) (provider.Anime, error) {
	if err := ctx.Err(); err != nil {
		return provider.Anime{}, err
	}
	return crunchyrollTitle(id)
}

func (Crunchyroll) Episodes(context.Context, provider.EpisodeQuery) ([]provider.Episode, error) {
	return nil, provider.ErrUnsupported
}

func (c Crunchyroll) Resolve(ctx context.Context, query provider.EpisodeQuery, episodeID string) (provider.Playback, error) {
	if episodeID != "" {
		return provider.Playback{}, provider.ErrUnsupported
	}
	title, err := c.Details(ctx, query.AnimeID)
	if err != nil {
		return provider.Playback{}, err
	}
	return provider.Playback{Type: provider.ExternalURL, Target: title.URL}, nil
}
