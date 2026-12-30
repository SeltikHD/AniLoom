package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestValidation(t *testing.T) {
	path := filepath.Join("..", "..", "examples", "providers", "synthetic", "manifest.json")
	fixture, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseManifest(fixture); err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		"unknown SDK":                strings.Replace(string(fixture), `"sdk_version": 1`, `"sdk_version": 2`, 1),
		"reserved device":            strings.Replace(string(fixture), `"synthetic"`, `"nul"`, 1),
		"traversal":                  strings.Replace(string(fixture), `"provider.js"`, `"../outside.js"`, 1),
		"filesystem access":          strings.Replace(string(fixture), `"permissions": []`, `"permissions": ["filesystem"]`, 1),
		"network without permission": strings.Replace(string(fixture), `"network_origins": []`, `"network_origins": ["https://example.test"]`, 1),
		"trailing JSON":              string(fixture) + "{}",
	}
	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseManifest([]byte(value)); err == nil {
				t.Fatal("accepted invalid manifest")
			}
		})
	}
}

func TestLocalProviderInstallationAndApproval(t *testing.T) {
	store := Store{Dir: filepath.Join(t.TempDir(), "providers")}
	path := filepath.Join("..", "..", "examples", "providers", "synthetic")
	if _, err := store.Add(path); err != nil {
		t.Fatal(err)
	}
	assertApproved := func(want bool) {
		t.Helper()
		installed, err := store.Info("synthetic")
		if err != nil || installed.Approved != want {
			t.Fatalf("approved = %v, err = %v", installed.Approved, err)
		}
	}
	assertApproved(false)
	if err := store.Approve("synthetic"); err != nil {
		t.Fatal(err)
	}
	assertApproved(true)
	entry := filepath.Join(store.Dir, "synthetic", "provider.js")
	if err := os.WriteFile(entry, []byte("throw new Error('fixture');"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertApproved(false)
	if _, err := store.Add(path); err == nil {
		t.Fatal("duplicate installation succeeded")
	}
	if err := store.Approve("synthetic"); err != nil {
		t.Fatal(err)
	}
	if err := store.Disable("synthetic"); err != nil {
		t.Fatal(err)
	}
	assertApproved(false)
	if err := store.Remove("synthetic"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Info("synthetic"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed package is accessible: %v", err)
	}
	if _, err := store.Add("https://example.test/provider"); err == nil {
		t.Fatal("remote installation was accepted")
	}
}

type fixtureProvider struct {
	Provider
	id     string
	search func(context.Context, string) ([]Anime, error)
}

func (p fixtureProvider) Metadata() Metadata {
	return Metadata{ID: p.id}
}

func (p fixtureProvider) Search(ctx context.Context, query string) ([]Anime, error) {
	return p.search(ctx, query)
}

func TestSearchKeepsPartialResults(t *testing.T) {
	found := fixtureProvider{id: "local", search: func(context.Context, string) ([]Anime, error) {
		return []Anime{{ID: "1", Title: "Synthetic Title"}}, nil
	}}
	unavailable := fixtureProvider{id: "unavailable", search: func(context.Context, string) ([]Anime, error) {
		return nil, errors.New("fixture unavailable")
	}}
	registry := NewRegistry(unavailable, found)
	result, err := registry.Search(t.Context(), "synthetic", "")
	if err != nil || len(result.Results) != 1 || result.Results[0].Provider != "local" || result.Warnings["unavailable"] == "" {
		t.Fatalf("result = %#v, err = %v", result, err)
	}
}

func TestGroupResultsOnlyMergesCompatibleStableIDs(t *testing.T) {
	results := []Result{
		{Provider: "one", Anime: Anime{AniListID: 1, Format: "TV", Title: "A"}},
		{Provider: "two", Anime: Anime{AniListID: 1, Format: "TV", Title: "B"}},
		{Provider: "two", Anime: Anime{AniListID: 1, Format: "MOVIE", Title: "A"}},
		{Provider: "one", Anime: Anime{AniListID: 2, Format: "TV", Title: "A"}},
		{Provider: "one", Anime: Anime{Title: "A"}},
	}
	groups := GroupResults(results)
	if len(groups) != 4 || len(groups[0]) != 2 {
		t.Fatalf("unexpected groups: %#v", groups)
	}
}
