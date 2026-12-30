package js

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestGuardedMediaMP4Relay(t *testing.T) {
	var requests atomic.Int32
	media := []byte("\x00\x00\x00\x18ftypisomfixture")
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("relay forwarded a credential header")
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Location", "http://127.0.0.1/other")
		w.Header().Set("Set-Cookie", "discard=yes")
		_, _ = w.Write(media)
	}))
	defer source.Close()
	u, _ := url.Parse(source.URL)
	relay, closeRelay, err := serveMedia(t.Context(), source.Client(), u)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRelay()
	req, _ := http.NewRequest(http.MethodGet, relay, nil)
	req.Header.Set("Cookie", "fixture=secret")
	req.Header.Set("Authorization", "Bearer fixture")
	reply, err := source.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer reply.Body.Close()
	body, _ := io.ReadAll(reply.Body)
	if !bytes.Equal(body, media) || reply.Header.Get("Location") != "" || reply.Header.Get("Set-Cookie") != "" {
		t.Fatalf("invalid relay result: %s %+v", body, reply.Header)
	}
	req, _ = http.NewRequest(http.MethodGet, relay, nil)
	req.Header.Set("Range", "bytes=0-1,3-4")
	reply, err = source.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer reply.Body.Close()
	if reply.StatusCode != 400 || requests.Load() != 2 {
		t.Fatal("unexpected range reached upstream")
	}
}

func TestGuardedMediaRejectsPlaylistsAndPrivateOrigins(t *testing.T) {
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = io.WriteString(w, "#EXTM3U\n#EXTINF:42")
	}))
	defer source.Close()
	u, _ := url.Parse(source.URL)
	if _, closeRelay, err := serveMedia(t.Context(), source.Client(), u); err == nil {
		closeRelay()
		t.Fatal("playlist was accepted")
	}
	if _, err := checkedURL(source.URL, []string{source.URL}, true); err == nil {
		t.Fatal("private destination was approved")
	}
}
