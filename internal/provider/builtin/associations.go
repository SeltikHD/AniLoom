package builtin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/SeltikHD/AniLoom/internal/provider"
)

func (l Local) associationPath(id string) string {
	return filepath.Join(l.AssociationsDir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(id))))
}

func (l Local) withAssociation(anime provider.Anime) provider.Anime {
	if l.AssociationsDir == "" || anime.ID == "" {
		return anime
	}
	f, err := os.Open(l.associationPath(anime.ID))
	if err != nil {
		return anime
	}
	defer f.Close()
	var link struct {
		ID     int
		Format string
	}
	if json.NewDecoder(io.LimitReader(f, 4096)).Decode(&link) == nil && link.ID > 0 {
		anime.AniListID, anime.Format = link.ID, link.Format
	}
	return anime
}

// SetAssociation records an explicit AniList choice for this local title.
// Season folders can be configured as separate top-level titles.
func (l Local) SetAssociation(ctx context.Context, id string, media provider.Anime) error {
	if l.AssociationsDir == "" {
		return errors.New("library configuration directory is unavailable")
	}
	if _, err := l.show(ctx, id); err != nil {
		return err
	}
	file := l.associationPath(id)
	if media.AniListID <= 0 {
		err := os.Remove(file)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(l.AssociationsDir, 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(l.AssociationsDir, ".association-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	err = json.NewEncoder(temp).Encode(struct {
		ID     int
		Format string
	}{media.AniListID, media.Format})
	if err := errors.Join(err, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), file)
}
