package tracking

import "testing"

func TestWatchingProgressPersistsAndCanBeMarked(t *testing.T) {
	needSQLite(t)
	isolatedHome(t)
	entry := Watching{Provider: "local", AnimeID: "test", EpisodeID: "one", Episode: 1,
		Title: "Synthetic", Position: 42, Duration: 100, State: "in-progress"}
	if err := SaveWatching(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
	if err := CloseGlobalTracker(); err != nil {
		t.Fatal(err)
	}
	rows, err := WatchingHistory(t.Context(), 10)
	if err != nil || len(rows) != 1 || rows[0].Position != 42 {
		t.Fatalf("reopened progress: %#v %v", rows, err)
	}
	id := rows[0].ID
	entry.State, entry.Position = "launched", 0
	if err := SaveWatching(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
	rows, err = WatchingHistory(t.Context(), 10)
	if err != nil || len(rows) != 1 || rows[0].Position != 42 || rows[0].State != "in-progress" {
		t.Fatalf("launch reset progress: %#v %v", rows, err)
	}
	if err := MarkWatching(t.Context(), id, "watched"); err != nil {
		t.Fatal(err)
	}
	rows, err = WatchingHistory(t.Context(), 10)
	if err != nil || len(rows) != 1 || rows[0].State != "watched" || rows[0].Position != 0 {
		t.Fatalf("manual mark: %#v %v", rows, err)
	}
}
