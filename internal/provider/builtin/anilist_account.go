package builtin

import (
	"context"
	"errors"
	"slices"
)

type ListEntry struct {
	MediaID   int    `json:"media_id"`
	Progress  int    `json:"progress"`
	Status    string `json:"status"`
	UpdatedAt int64  `json:"updated_at"`
}

func NewAniListAccount(token string) *AniList {
	a := NewAniList()
	a.token = token
	return a
}

func (a *AniList) accountRequest(ctx context.Context, query string, vars map[string]any, data any) error {
	if a.token == "" {
		return errors.New("AniList login is required")
	}
	return a.request(ctx, query, vars, data)
}

func (a *AniList) Viewer(ctx context.Context) (string, error) {
	var data struct{ Viewer struct{ Name string } }
	err := a.accountRequest(ctx, `query { Viewer { name } }`, nil, &data)
	if err == nil && data.Viewer.Name == "" {
		err = errors.New("AniList session is unavailable")
	}
	return data.Viewer.Name, err
}

func (a *AniList) WatchingList(ctx context.Context) ([]ListEntry, error) {
	name, err := a.Viewer(ctx)
	if err != nil {
		return nil, err
	}
	var data struct {
		MediaListCollection struct {
			Lists []struct {
				Entries []struct {
					MediaId, Progress int
					Status            string
					UpdatedAt         int64
				}
			}
		}
	}
	if err := a.accountRequest(ctx, `query($name:String!){MediaListCollection(userName:$name,type:ANIME){lists{entries{mediaId progress status updatedAt}}}}`, map[string]any{"name": name}, &data); err != nil {
		return nil, err
	}
	rows := []ListEntry{}
	seen := map[int]bool{}
	for _, list := range data.MediaListCollection.Lists {
		for _, e := range list.Entries {
			if !seen[e.MediaId] {
				seen[e.MediaId] = true
				rows = append(rows, ListEntry{e.MediaId, e.Progress, e.Status, e.UpdatedAt})
			}
		}
	}
	return rows, nil
}

func (a *AniList) Favorites(ctx context.Context, page int) ([]int, error) {
	var data struct {
		Viewer struct {
			Favourites struct {
				Anime struct{ Nodes []struct{ ID int } }
			}
		}
	}
	err := a.accountRequest(ctx, `query($page:Int!){Viewer{favourites{anime(page:$page,perPage:30){nodes{id}}}}}`, map[string]any{"page": page}, &data)
	ids := []int{}
	for _, m := range data.Viewer.Favourites.Anime.Nodes {
		ids = append(ids, m.ID)
	}
	return ids, err
}

func (a *AniList) Entry(ctx context.Context, mediaID int) (ListEntry, error) {
	var data struct {
		Media *struct {
			MediaListEntry *struct {
				Progress  int
				Status    string
				UpdatedAt int64
			}
		}
	}
	err := a.accountRequest(ctx, `query($id:Int!){Media(id:$id,type:ANIME){mediaListEntry{progress status updatedAt}}}`, map[string]any{"id": mediaID}, &data)
	if err != nil {
		return ListEntry{}, err
	}
	if data.Media == nil {
		return ListEntry{}, errors.New("AniList title is unavailable")
	}
	e := data.Media.MediaListEntry
	if e == nil {
		return ListEntry{MediaID: mediaID}, nil
	}
	return ListEntry{mediaID, e.Progress, e.Status, e.UpdatedAt}, nil
}

// Sync checks the reviewed remote revision immediately before an explicit write.
func (a *AniList) Sync(ctx context.Context, mediaID, progress int, status string, expected int64) error {
	if mediaID < 1 || progress < 0 || (status != "" && !slices.Contains([]string{"PLANNING", "CURRENT", "COMPLETED", "PAUSED", "DROPPED", "REPEATING"}, status)) {
		return errors.New("invalid AniList media ID, progress, or status")
	}
	before, err := a.Entry(ctx, mediaID)
	if err != nil {
		return err
	}
	if before.UpdatedAt != expected || before.Progress > progress {
		return errors.New("AniList progress is newer or higher; review the current entry before syncing")
	}
	vars := map[string]any{"id": mediaID, "progress": progress}
	if status != "" {
		vars["status"] = status
	}
	var data struct{ SaveMediaListEntry *struct{ ID int } }
	err = a.accountRequest(ctx, `mutation($id:Int!,$progress:Int!,$status:MediaListStatus){SaveMediaListEntry(mediaId:$id,progress:$progress,status:$status){id}}`, vars, &data)
	if err == nil && data.SaveMediaListEntry == nil {
		err = errors.New("AniList did not confirm the update")
	}
	return err
}
