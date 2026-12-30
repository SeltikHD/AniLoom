package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SeltikHD/AniLoom/internal/provider"
)

func TestLocalLibrary(t *testing.T) {
	dir := t.TempDir()
	series := filepath.Join(dir, "Synthetic Title")
	if err := os.Mkdir(series, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"02.mkv", "01.mkv", ".hidden.mkv", "subtitles.srt"} {
		if err := os.WriteFile(filepath.Join(series, name), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	local := Local{Roots: []string{dir}}
	results, err := local.Search(t.Context(), "synthetic")
	if err != nil || len(results) != 1 || results[0].EpisodeCount != 2 {
		t.Fatalf("results = %#v, err = %v", results, err)
	}
	query := provider.EpisodeQuery{AnimeID: results[0].ID}
	episodes, err := local.Episodes(t.Context(), query)
	if err != nil || len(episodes) != 2 || episodes[1].Title != "02.mkv" {
		t.Fatalf("episodes = %#v, err = %v", episodes, err)
	}
	playback, err := local.Resolve(t.Context(), query, episodes[1].ID)
	if err != nil || playback.Type != provider.LocalFile || filepath.Base(playback.Target) != "02.mkv" {
		t.Fatalf("playback = %#v, err = %v", playback, err)
	}
	if _, err := local.Resolve(t.Context(), query, filepath.Join(dir, "outside.mkv")); err == nil {
		t.Fatal("resolved a path outside the selected title")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := local.Search(ctx, "synthetic"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled search: %v", err)
	}
}

func TestCrunchyrollResolvesOnlyOfficialLinks(t *testing.T) {
	var c Crunchyroll
	query := provider.EpisodeQuery{AnimeID: "https://www.crunchyroll.com/pt-br/watch/TEST001/paper-moon?tracking=ignored"}
	playback, err := c.Resolve(t.Context(), query, "")
	want := "https://www.crunchyroll.com/pt-br/watch/TEST001/paper-moon"
	if err != nil || playback.Type != provider.ExternalURL || playback.Target != want {
		t.Fatalf("playback = %#v, err = %v", playback, err)
	}
	for _, id := range []string{
		"https://www.crunchyroll.com.example.test/watch/TEST001",
		"https://www.crunchyroll.com@evil.example/watch/TEST001",
		"https://www.crunchyroll.com/watch/TEST001/%2Fredirect",
		"https://www.crunchyroll.com/redirect",
		"http://www.crunchyroll.com/watch/TEST001",
	} {
		if _, err := c.Resolve(t.Context(), provider.EpisodeQuery{AnimeID: id}, ""); err == nil {
			t.Errorf("accepted %s", id)
		}
	}
}

func TestAniListMetadataAndRateLimit(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Variables map[string]string
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&request) != nil || request.Variables["title"] != "paper moon" {
			t.Error("unexpected GraphQL request")
		}
		if requests.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"data":{"Page":{"media":[{"id":17,"title":{"english":"Paper Moon"},"format":"TV","episodes":3}]}}}`))
			return
		}
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	a := NewAniList()
	a.endpoint = server.URL
	items, err := a.Search(t.Context(), "paper moon")
	if err != nil || len(items) != 1 || items[0].AniListID != 17 || items[0].EpisodeCount != 3 {
		t.Fatalf("items = %#v, err = %v", items, err)
	}
	if _, err := a.Search(t.Context(), "paper moon"); err == nil {
		t.Fatal("expected an HTTP rate-limit error")
	}
	if _, err := a.Search(t.Context(), "paper moon"); err == nil || !strings.Contains(err.Error(), "retry") || requests.Load() != 2 {
		t.Fatalf("expected local backoff, got %v after %d requests", err, requests.Load())
	}
}

func TestLocalSeasonAndEpisodeOrdering(t *testing.T) {
	dir := t.TempDir()
	title := filepath.Join(dir, "Synthetic")
	if err := os.Mkdir(title, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"Title_S02E10.mkv", "Title_S02E2.mkv", "Title_S01E1.mkv"} {
		if err := os.WriteFile(filepath.Join(title, file), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	local := Local{Roots: []string{dir}}
	seasons, err := local.Seasons(t.Context(), title)
	if err != nil || len(seasons) != 2 || seasons[1].ID != "2" {
		t.Fatalf("seasons: %v %v", seasons, err)
	}
	episodes, err := local.Episodes(t.Context(), provider.EpisodeQuery{AnimeID: title, SeasonID: "2"})
	if err != nil || len(episodes) != 2 || episodes[0].Number != 2 || episodes[1].Number != 10 {
		t.Fatalf("episodes: %v %v", episodes, err)
	}
}

func TestLibraryAssociationPersistsAndCanBeReplaced(t *testing.T) {
	root := t.TempDir()
	id := filepath.Join(root, "Title")
	if err := os.Mkdir(id, 0700); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(id, "01.mp4")
	if err := os.WriteFile(video, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	local := Local{Roots: []string{root}, AssociationsDir: t.TempDir()}
	for _, link := range []int{128, 932, 0} {
		if err := local.SetAssociation(t.Context(), id, provider.Anime{AniListID: link, Format: "TV"}); err != nil {
			t.Fatal(err)
		}
		loaded := Local{Roots: local.Roots, AssociationsDir: local.AssociationsDir}
		rows, err := loaded.Search(t.Context(), "Title")
		if err != nil || len(rows) != 1 || rows[0].AniListID != link {
			t.Fatalf("association %d: %+v %v", link, rows, err)
		}
	}
	if data, err := os.ReadFile(video); err != nil || string(data) != "video" {
		t.Fatal("media was changed")
	}
}
