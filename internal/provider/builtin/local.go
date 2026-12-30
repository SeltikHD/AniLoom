package builtin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"aniloom.local/aniloom/internal/downloads"
	"aniloom.local/aniloom/internal/provider"
)

type Local struct {
	Roots []string
}

func (Local) Metadata() provider.Metadata {
	return provider.Metadata{ID: "local", Name: "Local Library", Capabilities: []provider.Capability{provider.LocalMedia}}
}

func (l Local) Health(ctx context.Context) error {
	if len(l.Roots) == 0 {
		return errors.New("set ANILOOM_LIBRARY_DIRS to one or more media directories")
	}
	for _, root := range l.Roots {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := localRoot(root); err != nil {
			return err
		}
	}
	return nil
}

func localRoot(root string) (string, error) {
	path, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a media directory", root)
	}
	return path, nil
}

type localShow struct {
	anime provider.Anime
	files []string
}

func (l Local) catalog(ctx context.Context) (map[string]localShow, error) {
	shows := make(map[string]localShow)
	var issues []error
	for _, root := range l.Roots {
		if err := ctx.Err(); err != nil {
			return shows, err
		}
		root, err := localRoot(root)
		if err != nil {
			issues = append(issues, err)
			continue
		}
		videos, err := downloads.ScanContext(ctx, []string{root})
		if err != nil {
			issues = append(issues, err)
		}
		for _, video := range videos {
			relative, err := filepath.Rel(root, video.Path)
			if err != nil {
				continue
			}
			group, _, nested := strings.Cut(relative, string(filepath.Separator))
			id := filepath.Join(root, group)
			title := group
			if !nested {
				title = strings.TrimSuffix(title, filepath.Ext(title))
			}
			show := shows[id]
			if !slices.Contains(show.files, video.Path) {
				show.files = append(show.files, video.Path)
			}
			show.anime = provider.Anime{ID: id, Title: title, EpisodeCount: len(show.files)}
			shows[id] = show
		}
	}
	return shows, errors.Join(issues...)
}

func (l Local) Search(ctx context.Context, query string) ([]provider.Anime, error) {
	catalog, err := l.catalog(ctx)
	var results []provider.Anime
	for _, show := range catalog {
		if strings.Contains(strings.ToLower(show.anime.Title), strings.ToLower(strings.TrimSpace(query))) {
			results = append(results, show.anime)
		}
	}
	slices.SortFunc(results, func(a, b provider.Anime) int {
		if order := strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return results, err
}

func (l Local) show(ctx context.Context, id string) (localShow, error) {
	if err := ctx.Err(); err != nil {
		return localShow{}, err
	}
	for _, root := range l.Roots {
		root, err := localRoot(root)
		if err != nil || filepath.Dir(id) != root || filepath.Clean(id) != id || strings.HasPrefix(filepath.Base(id), ".") {
			continue
		}
		info, err := os.Lstat(id)
		if err != nil {
			return localShow{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			break
		}
		videos, err := downloads.ScanContext(ctx, []string{id})
		if err != nil {
			return localShow{}, err
		}
		if len(videos) == 0 {
			break
		}
		files := make([]string, 0, len(videos))
		for _, video := range videos {
			files = append(files, video.Path)
		}
		slices.Sort(files)
		title := filepath.Base(id)
		if !info.IsDir() {
			title = strings.TrimSuffix(title, filepath.Ext(title))
		}
		return localShow{anime: provider.Anime{ID: id, Title: title, EpisodeCount: len(files)}, files: files}, nil
	}
	return localShow{}, fmt.Errorf("local title %q is unavailable", id)
}

func (l Local) Details(ctx context.Context, id string) (provider.Anime, error) {
	show, err := l.show(ctx, id)
	return show.anime, err
}

func (l Local) Episodes(ctx context.Context, query provider.EpisodeQuery) ([]provider.Episode, error) {
	show, err := l.show(ctx, query.AnimeID)
	if err != nil {
		return nil, err
	}
	episodes := make([]provider.Episode, 0, len(show.files))
	for i, path := range show.files {
		episodes = append(episodes, provider.Episode{ID: path, Number: i + 1, Title: filepath.Base(path)})
	}
	return episodes, nil
}

func (l Local) Resolve(ctx context.Context, query provider.EpisodeQuery, id string) (provider.Playback, error) {
	show, err := l.show(ctx, query.AnimeID)
	if err != nil {
		return provider.Playback{}, err
	}
	if !slices.Contains(show.files, id) {
		return provider.Playback{}, fmt.Errorf("local episode %q is unavailable", id)
	}
	return provider.Playback{Type: provider.LocalFile, Target: id}, nil
}
