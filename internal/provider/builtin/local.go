package builtin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/SeltikHD/AniLoom/internal/downloads"
	"github.com/SeltikHD/AniLoom/internal/provider"
)

type Local struct {
	Roots           []string
	AssociationsDir string
}

func (Local) Metadata() provider.Metadata {
	return provider.Metadata{ID: "local", Name: "Local Library", Capabilities: []provider.Capability{provider.LocalMedia, provider.Seasons}}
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
			results = append(results, l.withAssociation(show.anime))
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
	return l.withAssociation(show.anime), err
}

func (l Local) Episodes(ctx context.Context, query provider.EpisodeQuery) ([]provider.Episode, error) {
	show, err := l.show(ctx, query.AnimeID)
	if err != nil {
		return nil, err
	}
	episodes := make([]provider.Episode, 0, len(show.files))
	files := show.files
	slices.SortStableFunc(files, func(a, b string) int {
		as, ae := fileNumbers(show.anime.ID, a)
		bs, be := fileNumbers(show.anime.ID, b)
		if order := cmp.Compare(as, bs); order != 0 {
			return order
		}
		return cmp.Compare(ae, be)
	})
	for _, path := range files {
		season, episode := fileNumbers(show.anime.ID, path)
		if query.SeasonID != "" && query.SeasonID != strconv.Itoa(season) {
			continue
		}
		// No season retains the flat CLI numbering across the title.
		if query.SeasonID == "" || episode == 0 {
			episode = len(episodes) + 1
		}
		episodes = append(episodes, provider.Episode{ID: path, Number: episode, Title: filepath.Base(path)})
	}
	return episodes, nil
}

func (l Local) Resolve(ctx context.Context, query provider.EpisodeQuery, id string) (provider.Playback, error) {
	show, err := l.show(ctx, query.AnimeID)
	if err != nil {
		return provider.Playback{}, err
	}
	season, _ := fileNumbers(query.AnimeID, id)
	if !slices.Contains(show.files, id) || (query.SeasonID != "" && query.SeasonID != strconv.Itoa(season)) {
		return provider.Playback{}, fmt.Errorf("local episode %q is unavailable", id)
	}
	return provider.Playback{Type: provider.LocalFile, Target: id}, nil
}

var (
	seasonEpisode = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s([0-9]{1,3})[ ._-]*e([0-9]{1,4})(?:$|[^a-z0-9])`)
	seasonFolder  = regexp.MustCompile(`(?i)^season[ ._-]*([0-9]{1,3})$`)
	episodeNumber = regexp.MustCompile(`(?i)(?:^|[ ._-])(?:ep(?:isode)?[ ._-]*)?([0-9]{1,3})$`)
)

func fileNumbers(root, path string) (season, episode int) {
	name := filepath.Base(path)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	if m := seasonEpisode.FindStringSubmatch(name); m != nil {
		season, _ = strconv.Atoi(m[1])
		episode, _ = strconv.Atoi(m[2])
		return
	}
	if rel, err := filepath.Rel(root, path); err == nil {
		for _, dir := range strings.Split(filepath.Dir(rel), string(filepath.Separator)) {
			if m := seasonFolder.FindStringSubmatch(dir); m != nil {
				season, _ = strconv.Atoi(m[1])
				break
			}
		}
	}
	if m := episodeNumber.FindStringSubmatch(name); m != nil {
		episode, _ = strconv.Atoi(m[1])
	}
	return
}

func (l Local) Seasons(ctx context.Context, id string) ([]provider.Season, error) {
	show, err := l.show(ctx, id)
	if err != nil {
		return nil, err
	}
	var numbers []int
	for _, path := range show.files {
		season, _ := fileNumbers(id, path)
		if !slices.Contains(numbers, season) {
			numbers = append(numbers, season)
		}
	}
	if len(numbers) == 1 && numbers[0] == 0 {
		return nil, nil
	}
	slices.Sort(numbers)
	seasons := make([]provider.Season, 0, len(numbers))
	for _, season := range numbers {
		title := fmt.Sprintf("Season %d", season)
		if season == 0 {
			title = "Specials / unclassified"
		}
		seasons = append(seasons, provider.Season{ID: strconv.Itoa(season), Title: title})
	}
	return seasons, nil
}
