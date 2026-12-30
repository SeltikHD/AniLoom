package tracking

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const watchingSchema = `CREATE TABLE IF NOT EXISTS watching_progress (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	provider TEXT NOT NULL,
	anime_id TEXT NOT NULL,
	season_id TEXT NOT NULL,
	language TEXT NOT NULL,
	episode_id TEXT NOT NULL,
	title TEXT NOT NULL,
	episode INTEGER NOT NULL,
	position INTEGER NOT NULL,
	duration INTEGER NOT NULL,
	state TEXT NOT NULL,
	updated INTEGER NOT NULL,
	UNIQUE(provider, anime_id, season_id, language, episode_id)
)`

type Watching struct {
	ID        int64  `json:"id"`
	Provider  string `json:"provider"`
	AnimeID   string `json:"anime_id"`
	SeasonID  string `json:"season_id,omitempty"`
	Language  string `json:"language,omitempty"`
	EpisodeID string `json:"episode_id"`
	Title     string `json:"title"`
	Episode   int    `json:"episode"`
	Position  int    `json:"position"`
	Duration  int    `json:"duration"`
	State     string `json:"state"`
	Updated   int64  `json:"updated"`
}

func SaveWatching(ctx context.Context, entry Watching) error {
	t := sharedTracker()
	if t == nil {
		return ErrTrackerNotInited
	}
	_, err := t.db.ExecContext(ctx, `INSERT INTO watching_progress
		(provider, anime_id, season_id, language, episode_id, title, episode, position, duration, state, updated)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(provider, anime_id, season_id, language, episode_id) DO UPDATE SET
			title=excluded.title, episode=excluded.episode,
			position=CASE WHEN excluded.state='launched' THEN position ELSE excluded.position END,
			duration=CASE WHEN excluded.state='launched' THEN duration ELSE excluded.duration END,
			state=CASE WHEN excluded.state='launched' THEN state ELSE excluded.state END,
			updated=excluded.updated`,
		entry.Provider, entry.AnimeID, entry.SeasonID, entry.Language, entry.EpisodeID, entry.Title,
		entry.Episode, entry.Position, entry.Duration, entry.State, time.Now().UnixMilli())
	return err
}

func WatchingHistory(ctx context.Context, limit int) ([]Watching, error) {
	t := sharedTracker()
	if t == nil {
		return nil, ErrTrackerNotInited
	}
	rows, err := t.db.QueryContext(ctx, `SELECT id, provider, anime_id, season_id, language, episode_id, title,
		episode, position, duration, state, updated FROM watching_progress ORDER BY updated DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []Watching{}
	for rows.Next() {
		var e Watching
		if err := rows.Scan(&e.ID, &e.Provider, &e.AnimeID, &e.SeasonID, &e.Language, &e.EpisodeID,
			&e.Title, &e.Episode, &e.Position, &e.Duration, &e.State, &e.Updated); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func MarkWatching(ctx context.Context, id int64, state string) error {
	if state != "watched" && state != "unwatched" {
		return errors.New("expected watched or unwatched")
	}
	t := sharedTracker()
	if t == nil {
		return ErrTrackerNotInited
	}
	result, err := t.db.ExecContext(ctx, "UPDATE watching_progress SET state=?,position=0,updated=? WHERE id=?", state, time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return sql.ErrNoRows
	}
	return err
}
