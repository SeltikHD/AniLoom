package builtin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAniListSyncRejectsConflictAndUpdatesExplicitly(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("missing authorization")
		}
		var req struct {
			Query     string
			Variables map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if strings.HasPrefix(req.Query, "mutation") {
			calls++
			if req.Variables["progress"] != float64(6) || req.Variables["status"] != "CURRENT" {
				t.Errorf("bad mutation: %+v", req)
			}
			fmt.Fprint(w, `{"data":{"SaveMediaListEntry":{"id":2}}}`)
			return
		}
		fmt.Fprint(w, `{"data":{"Media":{"mediaListEntry":{"progress":5,"status":"PAUSED","updatedAt":123}}}}`)
	}))
	defer server.Close()
	a := NewAniListAccount("synthetic")
	a.endpoint = server.URL
	for _, test := range []struct {
		progress int
		revision int64
	}{{4, 123}, {6, 122}} {
		if err := a.Sync(t.Context(), 1, test.progress, "CURRENT", test.revision); err == nil {
			t.Fatal("conflicting sync succeeded")
		}
	}
	if calls != 0 {
		t.Fatal("conflict sent mutation")
	}
	if err := a.Sync(t.Context(), 1, 6, "CURRENT", 123); err != nil || calls != 1 {
		t.Fatalf("sync: %v, calls %d", err, calls)
	}
}
