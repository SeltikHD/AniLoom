// Package provider defines the boundary shared by built-in and future external providers.
package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Capability string

const (
	MetadataOnly      Capability = "metadata-only"
	LocalMedia        Capability = "local-media"
	DirectStream      Capability = "authorized-stream"
	BrowserPlayback   Capability = "external-browser"
	Seasons           Capability = "seasons"
	LanguageSelection Capability = "language-selection"
)

type Metadata struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Languages    []string     `json:"languages,omitempty"`
	Capabilities []Capability `json:"capabilities"`
}

type Anime struct {
	ID                    string            `json:"id"`
	Title                 string            `json:"title"`
	Synopsis              string            `json:"synopsis,omitempty"`
	Year                  int               `json:"year,omitempty"`
	Format                string            `json:"format,omitempty"`
	URL                   string            `json:"url,omitempty"`
	LinkKind              string            `json:"link_kind,omitempty"`
	AniListID             int               `json:"anilist_id,omitempty"`
	EpisodeCount          int               `json:"episode_count,omitempty"`
	OfficialLinks         []string          `json:"official_links,omitempty"`
	OfficialEpisodeTitles map[string]string `json:"official_episode_titles,omitempty"`
	AlternativeTitles     []string          `json:"alternative_titles,omitempty"`
}

type Season struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Languages []string `json:"languages,omitempty"`
}

type EpisodeQuery struct {
	AnimeID  string `json:"anime_id"`
	SeasonID string `json:"season_id"`
	Language string `json:"language"`
}

type Episode struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Title  string `json:"title"`
}

type PlaybackType string

const (
	LocalFile        PlaybackType = "local-file"
	AuthorizedStream PlaybackType = "authorized-stream"
	ExternalURL      PlaybackType = "external-url"
)

type Playback struct {
	Type   PlaybackType `json:"type"`
	Target string       `json:"target"`
}

var ErrUnsupported = errors.New("operation unavailable for this provider")

// Provider IDs and content IDs are scoped to their owning provider. Implementations
// must honor cancellation. Metadata-only providers return ErrUnsupported for playback.
type Provider interface {
	Metadata() Metadata
	Search(context.Context, string) ([]Anime, error)
	Details(context.Context, string) (Anime, error)
	Episodes(context.Context, EpisodeQuery) ([]Episode, error)
	Resolve(context.Context, EpisodeQuery, string) (Playback, error)
}

type SeasonProvider interface {
	Seasons(context.Context, string) ([]Season, error)
}

type HealthChecker interface {
	Health(context.Context) error
}

type Registry struct {
	providers []Provider
}

func NewRegistry(providers ...Provider) Registry {
	return Registry{providers: slices.Clone(providers)}
}

func (r Registry) Providers() []Provider {
	return slices.Clone(r.providers)
}

func (r Registry) Find(id string) (Provider, bool) {
	for _, p := range r.providers {
		if p.Metadata().ID == id {
			return p, true
		}
	}
	return nil, false
}

type Result struct {
	Provider string `json:"provider"`
	Anime
}

type SearchReport struct {
	Results  []Result          `json:"results"`
	Warnings map[string]string `json:"warnings,omitempty"`
}

const RequestTimeout = 8 * time.Second

// Search preserves registry priority and provider order, including when some
// providers fail. A caller can filter to one provider by ID.
func (r Registry) Search(ctx context.Context, query, id string) (SearchReport, error) {
	report := SearchReport{Results: []Result{}, Warnings: map[string]string{}}
	if strings.TrimSpace(query) == "" {
		return report, errors.New("enter a search title")
	}
	providers := r.providers
	if id != "" {
		p, ok := r.Find(id)
		if !ok {
			return report, fmt.Errorf("unknown active provider %q", id)
		}
		providers = []Provider{p}
	}

	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	type response struct {
		index int
		items []Anime
		err   error
	}
	responses := make(chan response, len(providers))
	for i, p := range providers {
		go func() {
			items, err := p.Search(ctx, query)
			responses <- response{i, items, err}
		}()
	}
	results := make([][]Anime, len(providers))
	pending := make([]bool, len(providers))
	for i := range pending {
		pending[i] = true
	}
collect:
	for range providers {
		select {
		case entry := <-responses:
			pending[entry.index] = false
			results[entry.index] = entry.items
			if entry.err != nil {
				report.Warnings[providers[entry.index].Metadata().ID] = entry.err.Error()
			}
		case <-ctx.Done():
			break collect
		}
	}
	for i, p := range providers {
		id := p.Metadata().ID
		if pending[i] {
			report.Warnings[id] = ctx.Err().Error()
		}
		for _, item := range results[i] {
			report.Results = append(report.Results, Result{Provider: id, Anime: item})
		}
	}
	if len(report.Warnings) > 0 && len(report.Warnings) == len(providers) && len(report.Results) == 0 {
		return report, errors.New("all selected providers failed")
	}
	return report, nil
}

// GroupResults groups only explicit AniList identities. Conflicting known
// formats form separate groups, and missing IDs each keep their own row.
func GroupResults(results []Result) [][]Result {
	type identity struct {
		id     int
		format string
	}
	known := map[int]string{}
	conflicts := map[int]bool{}
	for _, result := range results {
		format := strings.ToUpper(strings.TrimSpace(result.Format))
		if result.AniListID <= 0 || format == "" {
			continue
		}
		if prev := known[result.AniListID]; prev != "" && prev != format {
			conflicts[result.AniListID] = true
		}
		known[result.AniListID] = format
	}
	var groups [][]Result
	index := map[identity]int{}
	for _, result := range results {
		key := identity{result.AniListID, strings.ToUpper(strings.TrimSpace(result.Format))}
		if key.id > 0 && (key.format != "" || !conflicts[key.id]) {
			if key.format == "" {
				key.format = known[key.id]
			}
			if i, ok := index[key]; ok {
				groups[i] = append(groups[i], result)
				continue
			}
			index[key] = len(groups)
		}
		groups = append(groups, []Result{result})
	}
	return groups
}
