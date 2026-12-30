package js

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/SeltikHD/AniLoom/internal/provider"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "--sandbox-test" {
		os.Exit(sandboxTestChild(os.Args[2], os.Args[3]))
	}
	if len(os.Args) == 2 && os.Args[1] == WorkerArg {
		if ServeWorker(os.Stdin, os.Stdout) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func needSandbox(t *testing.T) {
	t.Helper()
	if status, ok := Isolation(); runtime.GOOS == "linux" && !ok {
		t.Skip(status)
	}
}

func TestWorkerLifecycle(t *testing.T) {
	needSandbox(t)
	store := provider.Store{Dir: t.TempDir()}
	m, err := store.Add("../../../examples/providers/synthetic")
	if err != nil {
		t.Fatal(err)
	}
	p := Package{Store: store, Info: m.Metadata}
	if _, err := p.Search(t.Context(), "paper"); err == nil {
		t.Fatal("disabled script ran")
	}
	if err := store.Approve(m.ID); err != nil {
		t.Fatal(err)
	}
	results, err := p.Search(t.Context(), "paper")
	if err != nil || len(results) != 1 {
		t.Fatalf("search: %v %v", results, err)
	}
	query := provider.EpisodeQuery{AnimeID: results[0].ID}
	if _, err := p.Details(t.Context(), query.AnimeID); err != nil {
		t.Fatal(err)
	}
	episodes, err := p.Episodes(t.Context(), query)
	if err != nil || len(episodes) != 1 {
		t.Fatalf("episodes: %v %v", episodes, err)
	}
	playback, err := p.Resolve(t.Context(), query, episodes[0].ID)
	if err != nil || playback.Type != provider.ExternalURL {
		t.Fatalf("resolve: %v %v", playback, err)
	}
	if err := p.Health(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := store.Disable(m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Episodes(t.Context(), query); err == nil {
		t.Fatal("revoked script ran")
	}
	if err := store.Remove(m.ID); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerDeadlineAndLimits(t *testing.T) {
	needSandbox(t)
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	_, err := work(ctx, request{Method: "search", Script: "function search(){while(true){}}"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline: %v", err)
	}
	reply := evaluate(t.Context(), request{Method: "search", Script: `function search(){return "x".repeat(300000)}`})
	if reply.Error == nil || reply.Error.Code != "response" {
		t.Fatalf("oversized response: %v", reply.Error)
	}
}

func TestWorkerNetworkPermissions(t *testing.T) {
	req := request{Method: "search", Script: `function search(){
		return [typeof host.get, typeof require, typeof process];
	}`}
	reply := evaluate(t.Context(), req)
	if string(reply.Result) != `["undefined","undefined","undefined"]` {
		t.Fatalf("unexpected globals: %s", reply.Result)
	}
	req.Manifest.Permissions = []string{"network"}
	req.Manifest.NetworkOrigins = []string{"https://127.0.0.1"}
	req.Script = `function search(){return host.get("https://127.0.0.1/" )}`
	if reply := evaluate(t.Context(), req); reply.Error == nil || reply.Error.Code != "execution" {
		t.Fatalf("private destination was permitted: %v", reply.Error)
	}
	redirect, _ := http.NewRequest(http.MethodGet, "https://other.example.com/", nil)
	if redirectPolicy([]string{"https://example.com"})(redirect, nil) == nil {
		t.Fatal("unapproved redirect was permitted")
	}
	for _, addr := range []string{"::1", "100.100.100.200", "::ffff:169.254.169.254", "64:ff9b::a00:1"} {
		if publicIP(netip.MustParseAddr(addr)) {
			t.Errorf("non-public address was permitted: %s", addr)
		}
	}
}
