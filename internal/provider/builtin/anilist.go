package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SeltikHD/AniLoom/internal/provider"
	"github.com/SeltikHD/AniLoom/internal/scraper/netx"
	"github.com/SeltikHD/AniLoom/internal/util/jsonx"
)

type AniList struct {
	client   *http.Client
	endpoint string
	token    string
	mu       sync.Mutex
	next     time.Time
}

func NewAniList() *AniList {
	return &AniList{
		client: &http.Client{
			Timeout:       provider.RequestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		endpoint: "https://graphql.anilist.co",
	}
}

func (*AniList) Metadata() provider.Metadata {
	return provider.Metadata{ID: "anilist", Name: "AniList", Capabilities: []provider.Capability{provider.MetadataOnly}}
}

type aniListMedia struct {
	SeasonYear        int
	ID                int
	Title             struct{ English, Romaji, Native string }
	Format            string
	Description       string
	Episodes          int
	StreamingEpisodes []struct{ Title, URL string }
	ExternalLinks     []struct {
		Type string
		URL  string
	}
}

func (m aniListMedia) anime() provider.Anime {
	title := m.Title.English
	if title == "" {
		title = m.Title.Romaji
	}
	if title == "" {
		title = m.Title.Native
	}
	id := strconv.Itoa(m.ID)
	anime := provider.Anime{
		ID: id, Title: title, Format: m.Format, Synopsis: m.Description, Year: m.SeasonYear, AniListID: m.ID,
		EpisodeCount: m.Episodes, URL: "https://anilist.co/anime/" + id,
	}
	for _, alternative := range []string{m.Title.Romaji, m.Title.Native, m.Title.English} {
		if alternative != "" && alternative != title && !slices.Contains(anime.AlternativeTitles, alternative) {
			anime.AlternativeTitles = append(anime.AlternativeTitles, alternative)
		}
	}
	for _, episode := range m.StreamingEpisodes {
		if official, err := crunchyrollTitle(episode.URL); err == nil && official.LinkKind == "episode" &&
			!slices.Contains(anime.OfficialLinks, official.URL) && len(anime.OfficialLinks) < 10 {
			anime.OfficialLinks = append(anime.OfficialLinks, official.URL)
			if anime.OfficialEpisodeTitles == nil {
				anime.OfficialEpisodeTitles = make(map[string]string)
			}
			anime.OfficialEpisodeTitles[official.URL] = episode.Title
		}
	}
	for _, link := range m.ExternalLinks {
		if link.Type != "STREAMING" {
			continue
		}
		if official, err := crunchyrollTitle(link.URL); err == nil && !slices.Contains(anime.OfficialLinks, official.URL) {
			anime.OfficialLinks = append(anime.OfficialLinks, official.URL)
		}
	}
	return anime
}

const aniListFields = `id title { english romaji native } format seasonYear episodes description(asHtml:false) externalLinks { type url }`

func (a *AniList) Search(ctx context.Context, title string) ([]provider.Anime, error) {
	if strings.Contains(title, "://") {
		return nil, nil
	}
	const query = `query ($title: String!) {
		Page(page: 1, perPage: 15) {
			media(search: $title, type: ANIME, sort: SEARCH_MATCH) { ` + aniListFields + ` }
		}
	}`
	var data struct {
		Page struct{ Media []aniListMedia }
	}
	if err := a.request(ctx, query, map[string]any{"title": strings.TrimSpace(title)}, &data); err != nil {
		return nil, err
	}
	items := make([]provider.Anime, 0, len(data.Page.Media))
	for _, media := range data.Page.Media {
		if item := media.anime(); media.ID > 0 && item.Title != "" {
			items = append(items, item)
		}
	}
	return items, nil
}

func (a *AniList) Details(ctx context.Context, id string) (provider.Anime, error) {
	number, err := strconv.Atoi(id)
	if err != nil || number < 1 {
		return provider.Anime{}, fmt.Errorf("invalid AniList ID %q", id)
	}
	const query = `query ($id: Int!) { Media(id: $id, type: ANIME) { ` + aniListFields + ` streamingEpisodes { title url } } }`
	var data struct{ Media aniListMedia }
	if err := a.request(ctx, query, map[string]any{"id": number}, &data); err != nil {
		return provider.Anime{}, err
	}
	if data.Media.ID == 0 {
		return provider.Anime{}, errors.New("AniList title unavailable")
	}
	return data.Media.anime(), nil
}

func (a *AniList) request(ctx context.Context, query string, vars map[string]any, data any) error {
	a.mu.Lock()
	remaining := time.Until(a.next)
	a.mu.Unlock()
	if remaining > 0 {
		return fmt.Errorf("AniList rate limited; retry in %s", remaining.Round(time.Second))
	}
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", netx.APIUserAgent)
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.Header.Get("X-RateLimit-Remaining") == "0" {
		next := time.Now().Add(time.Minute)
		if secs, err := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 32); err == nil && secs > 0 {
			next = time.Now().Add(time.Duration(secs) * time.Second)
		} else if date, err := http.ParseTime(resp.Header.Get("Retry-After")); err == nil {
			next = date
		} else if ts, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			next = time.Unix(ts, 0)
		}
		a.mu.Lock()
		if next.After(a.next) {
			a.next = next
		}
		a.mu.Unlock()
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("AniList returned HTTP %d", resp.StatusCode)
	}
	reply := struct {
		Data   any
		Errors []struct{ Message string }
	}{Data: data}
	if err := jsonx.Decode(resp.Body, 1<<20, &reply); err != nil {
		return err
	}
	if len(reply.Errors) > 0 {
		if a.token != "" {
			return errors.New("AniList rejected the account request")
		}
		return fmt.Errorf("AniList: %q", reply.Errors[0].Message)
	}
	return nil
}

func (*AniList) Episodes(context.Context, provider.EpisodeQuery) ([]provider.Episode, error) {
	return nil, provider.ErrUnsupported
}

func (*AniList) Resolve(context.Context, provider.EpisodeQuery, string) (provider.Playback, error) {
	return provider.Playback{}, provider.ErrUnsupported
}
