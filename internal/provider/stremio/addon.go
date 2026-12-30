// Package stremio adapts explicitly approved HTTP addons to AniLoom providers.
package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/SeltikHD/AniLoom/internal/provider"
	"github.com/SeltikHD/AniLoom/internal/provider/js"
)

type Config struct {
	ID              string   `json:"id"`
	Name            string   `json:"name,omitempty"`
	MetadataOnly    bool     `json:"metadata_only,omitempty"`
	Manifest        string   `json:"manifest"`
	PlaybackOrigins []string `json:"playback_origins"`
}

type catalog struct {
	ID, Type string
	Extra    []struct {
		Name       string
		IsRequired bool
	}
}

type manifest struct {
	ID, Name  string
	Catalogs  []catalog
	Resources []json.RawMessage
}

type Addon struct {
	config   Config
	base     *url.URL
	client   *http.Client
	manifest manifest
}

var routeToken = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,160}$`)
var addonID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,35}$`)

func New(config Config) (*Addon, error) {
	u, err := url.Parse(config.Manifest)
	if err != nil || len(config.Manifest) > 4096 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Fragment != "" || u.RawQuery != "" || path.Base(u.Path) != "manifest.json" || !addonID.MatchString(config.ID) {
		return nil, errors.New("expected an addon ID and a public HTTPS manifest.json URL without credentials")
	}
	origin := "https://" + u.Host
	if err := js.ValidatePlaybackTarget(u.String(), []string{origin}, false); err != nil {
		return nil, err
	}
	for _, raw := range config.PlaybackOrigins {
		origin, err := url.Parse(raw)
		if err != nil || raw != origin.Scheme+"://"+origin.Host {
			return nil, errors.New("expected an exact playback origin")
		}
		if err := js.ValidatePlaybackTarget(raw, []string{raw}, true); err != nil {
			return nil, err
		}
	}
	return &Addon{config: config, base: u, client: js.RepositoryClient(origin)}, nil
}

func (a *Addon) Load(ctx context.Context) error {
	var m manifest
	if err := a.get(ctx, a.base, &m); err != nil {
		return err
	}
	if m.ID == "" || m.Name == "" || len(m.Catalogs) > 20 || len(m.Resources) > 20 {
		return errors.New("invalid or oversized Stremio manifest")
	}
	a.manifest = m
	a.config.Name = m.Name
	a.config.MetadataOnly = !a.supports("stream")
	return nil
}

func (a *Addon) get(ctx context.Context, u *url.URL, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return errors.New("invalid Stremio request")
	}
	res, err := a.client.Do(req)
	if err != nil {
		return errors.New("approved addon endpoint unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("addon returned HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (512<<10)+1))
	if err != nil || len(data) > 512<<10 || json.Unmarshal(data, out) != nil {
		return errors.New("invalid or oversized addon response")
	}
	return nil
}

func (a *Addon) resource(ctx context.Context, name, typ, id, extra string, out any) error {
	if !a.supports(name) || !routeToken.MatchString(id) || (typ != "movie" && typ != "series" && typ != "anime") {
		return provider.ErrUnsupported
	}
	for _, part := range []string{".", ".."} {
		if id == part {
			return provider.ErrUnsupported
		}
	}
	u := a.base.JoinPath("..", name, typ, id+".json")
	if extra != "" {
		// Use a single encoded path segment. The addon decodes the query-string-style extras.
		u = a.base.JoinPath("..", name, typ, id)
		u.RawPath = u.EscapedPath() + "/" + url.PathEscape(extra) + ".json"
		u.Path += "/" + extra + ".json"
	}
	return a.get(ctx, u, out)
}

func (a *Addon) supports(name string) bool {
	for _, raw := range a.manifest.Resources {
		var text string
		if json.Unmarshal(raw, &text) == nil && text == name {
			return true
		}
		var obj struct{ Name string }
		if json.Unmarshal(raw, &obj) == nil && obj.Name == name {
			return true
		}
	}
	return false
}

func (a *Addon) Metadata() provider.Metadata {
	name := a.config.Name
	if name == "" {
		name = a.config.ID
	}
	caps := []provider.Capability{provider.MetadataOnly}
	if !a.config.MetadataOnly {
		caps = []provider.Capability{provider.DirectStream, provider.BrowserPlayback}
	}
	return provider.Metadata{ID: "stremio-" + a.config.ID, Name: name, Capabilities: caps}
}

type video struct {
	ID, Title       string
	Season, Episode int
}
type meta struct {
	ID, Type, Name, Description string
	Videos                      []video
}

func mediaType(id string) (typ, key string, err error) {
	typ, key, ok := strings.Cut(id, "/")
	if !ok || !routeToken.MatchString(key) {
		return "", "", errors.New("invalid addon title ID")
	}
	return typ, key, nil
}
func (m meta) anime() provider.Anime {
	var format string
	switch m.Type {
	case "movie":
		format = "MOVIE"
	case "series":
		format = "TV"
	}
	return provider.Anime{ID: m.Type + "/" + m.ID, Title: m.Name, Format: format, EpisodeCount: len(m.Videos), Synopsis: m.Description}
}

func (a *Addon) loaded(ctx context.Context) (*Addon, error) {
	if a.manifest.ID != "" {
		return a, nil
	}
	copy := *a
	if err := copy.Load(ctx); err != nil {
		return nil, err
	}
	return &copy, nil
}

func (a *Addon) Search(ctx context.Context, query string) ([]provider.Anime, error) {
	a, err := a.loaded(ctx)
	if err != nil {
		return nil, err
	}
	var rows []provider.Anime
	var failures []error
	used := 0
	for _, c := range a.manifest.Catalogs {
		if used >= 3 {
			break
		}
		extra, skip := "", false
		for _, prop := range c.Extra {
			if prop.Name == "search" {
				extra = url.Values{"search": {query}}.Encode()
			} else if prop.IsRequired {
				skip = true
			}
		}
		if skip {
			continue
		}
		used++
		var reply struct{ Metas []meta }
		if err := a.resource(ctx, "catalog", c.Type, c.ID, extra, &reply); err != nil {
			failures = append(failures, err)
			continue
		}
		for _, m := range reply.Metas {
			if len(rows) >= 100 {
				break
			}
			if m.Type == "" {
				m.Type = c.Type
			}
			if m.Type == c.Type && routeToken.MatchString(m.ID) && m.Name != "" && (extra != "" || strings.Contains(strings.ToLower(m.Name), strings.ToLower(query))) {
				rows = append(rows, m.anime())
			}
		}
	}
	return rows, errors.Join(failures...)
}

func (a *Addon) meta(ctx context.Context, id string) (meta, error) {
	typ, key, err := mediaType(id)
	if err != nil {
		return meta{}, err
	}
	a, err = a.loaded(ctx)
	if err != nil {
		return meta{}, err
	}
	var reply struct{ Meta meta }
	if err := a.resource(ctx, "meta", typ, key, "", &reply); err != nil {
		return meta{}, err
	}
	m := reply.Meta
	if m.ID != key || m.Name == "" || (m.Type != "" && m.Type != typ) {
		return meta{}, errors.New("addon returned inconsistent metadata")
	}
	m.Type = typ
	return m, nil
}

func (a *Addon) Details(ctx context.Context, id string) (provider.Anime, error) {
	m, err := a.meta(ctx, id)
	return m.anime(), err
}
func (a *Addon) Episodes(ctx context.Context, q provider.EpisodeQuery) ([]provider.Episode, error) {
	m, err := a.meta(ctx, q.AnimeID)
	if err != nil {
		return nil, err
	}
	if m.Type == "movie" && len(m.Videos) == 0 {
		return []provider.Episode{{ID: m.ID, Number: 1, Title: m.Name}}, nil
	}
	var rows []provider.Episode
	for _, v := range m.Videos {
		if !routeToken.MatchString(v.ID) || (q.SeasonID != "" && q.SeasonID != strconv.Itoa(v.Season)) {
			continue
		}
		n := len(rows) + 1
		if q.SeasonID != "" && v.Episode > 0 {
			n = v.Episode
		}
		rows = append(rows, provider.Episode{ID: v.ID, Number: n, Title: v.Title})
	}
	return rows, nil
}

type Stream struct {
	Number      int                   `json:"number"`
	Name        string                `json:"name,omitempty"`
	Description string                `json:"description,omitempty"`
	Height      int                   `json:"height,omitempty"`
	Type        provider.PlaybackType `json:"type,omitempty"`
	Unavailable string                `json:"unavailable,omitempty"`
	Playback    provider.Playback     `json:"-"`
}

var namedHeight = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])(480|540|576|720|1080|1440|2160|4320)p(?:$|[^0-9a-z])`)

func (a *Addon) Streams(ctx context.Context, q provider.EpisodeQuery, episode string) ([]Stream, error) {
	typ, _, err := mediaType(q.AnimeID)
	if err != nil {
		return nil, err
	}
	a, err = a.loaded(ctx)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Streams []struct {
			Name, Title, Description         string
			URL, ExternalURL, InfoHash, YtID string
			BehaviorHints                    struct {
				ProxyHeaders json.RawMessage
				NotWebReady  bool
			}
		}
	}
	if err := a.resource(ctx, "stream", typ, episode, "", &reply); err != nil {
		return nil, err
	}
	if len(reply.Streams) > 100 {
		return nil, errors.New("addon returned too many streams")
	}
	rows := make([]Stream, 0, len(reply.Streams))
	for i, stream := range reply.Streams {
		row := Stream{Number: i + 1, Name: stream.Name, Description: stream.Description}
		if row.Description == "" {
			row.Description = stream.Title
		}
		if match := namedHeight.FindStringSubmatch(row.Name + " " + row.Description); match != nil {
			row.Height, _ = strconv.Atoi(match[1])
		}
		switch {
		case stream.InfoHash != "" || stream.YtID != "":
			row.Unavailable = "unsupported transport"
		case len(stream.BehaviorHints.ProxyHeaders) > 0 || stream.BehaviorHints.NotWebReady:
			row.Unavailable = "addon transport or proxy headers are unsupported"
		case stream.URL != "" && js.ValidatePlaybackTarget(stream.URL, a.config.PlaybackOrigins, true) == nil:
			row.Playback = provider.Playback{Type: provider.AuthorizedStream, Target: stream.URL}
		case stream.ExternalURL != "" && js.ValidatePlaybackTarget(stream.ExternalURL, a.config.PlaybackOrigins, false) == nil:
			row.Playback = provider.Playback{Type: provider.ExternalURL, Target: stream.ExternalURL}
		case stream.URL != "" || stream.ExternalURL != "":
			row.Unavailable = "playback origin is not approved"
		default:
			row.Unavailable = "unsupported transport"
		}
		row.Type = row.Playback.Type
		rows = append(rows, row)
	}
	return rows, nil
}

func (a *Addon) Resolve(ctx context.Context, q provider.EpisodeQuery, episode string) (provider.Playback, error) {
	rows, err := a.Streams(ctx, q, episode)
	if err != nil {
		return provider.Playback{}, err
	}
	for _, row := range rows {
		if row.Unavailable == "" {
			return row.Playback, nil
		}
	}
	return provider.Playback{}, errors.New("addon returned no supported target on an approved playback origin")
}

func (a *Addon) GuardStream(ctx context.Context, target string, options js.MediaOptions) (string, func(), error) {
	return js.GuardApprovedMedia(ctx, target, a.config.PlaybackOrigins, options)
}
func (a *Addon) CheckBrowserTarget(ctx context.Context, target string) error {
	return js.CheckApprovedBrowser(ctx, target, a.config.PlaybackOrigins)
}

func (a *Addon) ReviewedConfig() Config { return a.config }
