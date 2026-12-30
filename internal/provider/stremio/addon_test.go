package stremio

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/SeltikHD/AniLoom/internal/provider"
)

func TestSyntheticAddon(t *testing.T) {
	server := httptest.NewTLSServer(http.FileServer(http.Dir("../../../examples/providers/stremio")))
	defer server.Close()
	u, _ := url.Parse(server.URL + "/manifest.json")
	a := &Addon{base: u, client: server.Client(), config: Config{ID: "fixture", PlaybackOrigins: []string{"https://example.com"}}}
	if err := a.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := a.Search(t.Context(), "orbit")
	if err != nil || len(rows) != 1 {
		t.Fatalf("search: %+v %v", rows, err)
	}
	details, err := a.Details(t.Context(), rows[0].ID)
	if err != nil || details.Synopsis == "" {
		t.Fatalf("details: %+v %v", details, err)
	}
	query := provider.EpisodeQuery{AnimeID: details.ID}
	episodes, err := a.Episodes(t.Context(), query)
	if err != nil || len(episodes) != 1 {
		t.Fatalf("episodes: %+v %v", episodes, err)
	}
	target, err := a.Resolve(t.Context(), query, episodes[0].ID)
	if err != nil || target.Type != provider.ExternalURL || target.Target != "https://example.com/" {
		t.Fatalf("resolution: %+v %v", target, err)
	}
	streams, err := a.Streams(t.Context(), query, episodes[0].ID)
	if err != nil || len(streams) != 6 || streams[0].Unavailable == "" || streams[2].Height != 720 ||
		streams[2].Type != provider.AuthorizedStream || streams[3].Height != 1080 || streams[4].Unavailable == "" || streams[5].Unavailable == "" {
		t.Fatalf("stream choices: %+v %v", streams, err)
	}
	a.config.PlaybackOrigins = nil
	if _, err := a.Resolve(t.Context(), query, episodes[0].ID); err == nil {
		t.Fatal("unapproved target was accepted")
	}
}
