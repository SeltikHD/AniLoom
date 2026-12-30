package js

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxMediaBytes = 4 << 30

var byteRange = regexp.MustCompile(`^bytes=([0-9]{1,12})-([0-9]{0,12})$`)
var contentRange = regexp.MustCompile(`^bytes ([0-9]{1,12})-([0-9]{1,12})/([0-9]{1,12})$`)

func validMediaRange(resp *http.Response, span string) bool {
	if resp.StatusCode != http.StatusPartialContent {
		return true
	}
	requested := byteRange.FindStringSubmatch(span)
	actual := contentRange.FindStringSubmatch(resp.Header.Get("Content-Range"))
	if requested == nil || actual == nil {
		return false
	}
	start, _ := strconv.ParseInt(actual[1], 10, 64)
	end, _ := strconv.ParseInt(actual[2], 10, 64)
	total, _ := strconv.ParseInt(actual[3], 10, 64)
	from, _ := strconv.ParseInt(requested[1], 10, 64)
	to, _ := strconv.ParseInt(requested[2], 10, 64)
	return start == from && (requested[2] == "" || end <= to) && start <= end && end < total && total <= maxMediaBytes &&
		(resp.ContentLength < 0 || resp.ContentLength == end-start+1)
}

func (p Package) GuardStream(ctx context.Context, target string, options MediaOptions) (string, func(), error) {
	m, _, err := p.Store.ApprovedCode(p.Info.ID)
	if err != nil {
		return "", nil, err
	}
	return GuardApprovedMedia(ctx, target, m.PlaybackOrigins, options)
}

func GuardApprovedMedia(ctx context.Context, target string, origins []string, options MediaOptions) (string, func(), error) {
	validate := func(u *url.URL) error {
		_, err := checkedURL(u.String(), origins, true)
		return err
	}
	u, err := checkedURL(target, origins, true)
	if err != nil {
		return "", nil, err
	}
	transport := &http.Transport{DialContext: dialPublic, ResponseHeaderTimeout: 8 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 32 << 10, DisableCompression: true,
		MaxIdleConns: 8, IdleConnTimeout: 30 * time.Second}
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		req.Header.Del("Referer")
		if len(via) > 3 || (via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https") {
			return errors.New("media redirect rejected")
		}
		return validate(req.URL)
	}}
	endpoint, closeProxy, err := serveRelay(ctx, client, u, validate, options)
	if err != nil {
		transport.CloseIdleConnections()
		return "", nil, err
	}
	return endpoint, func() { closeProxy(); transport.CloseIdleConnections() }, nil
}

func mediaResponse(ctx context.Context, client *http.Client, u *url.URL, span string) (*http.Response, *bufio.Reader, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	if span != "" {
		req.Header.Set("Range", span)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, errors.New("approved media is unavailable")
	}
	body := bufio.NewReader(resp.Body)
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if (resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent) ||
		(kind != "video/mp4" && kind != "application/octet-stream") || resp.ContentLength > maxMediaBytes ||
		resp.Header.Get("Content-Encoding") != "" ||
		!validMediaRange(resp, span) {
		resp.Body.Close()
		return nil, nil, errors.New("expected a progressive MP4 response")
	}
	if resp.StatusCode == http.StatusOK || strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes 0-") {
		prefix, err := body.Peek(12)
		if err != nil || string(prefix[4:8]) != "ftyp" {
			resp.Body.Close()
			return nil, nil, errors.New("expected an MP4 file header")
		}
	}
	return resp, body, nil
}

// serveMedia retains the fixture entry point used by the progressive relay tests.
func serveMedia(ctx context.Context, client *http.Client, upstream *url.URL) (string, func(), error) {
	return serveRelay(ctx, client, upstream, func(*url.URL) error { return nil }, MediaOptions{})
}

type relayResource struct {
	url         *url.URL
	playlist    bool
	progressive bool
}
type mediaRelay struct {
	mu       sync.Mutex
	urls     map[string]relayResource
	paths    map[string]string
	prefix   string
	client   *http.Client
	validate func(*url.URL) error
	height   int
}

func (m *mediaRelay) register(u *url.URL, playlist bool) (string, error) {
	if err := m.validate(u); err != nil {
		return "", err
	}
	key := fmt.Sprintf("%t:%s", playlist, u)
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.paths[key]; p != "" {
		return p, nil
	}
	if len(m.paths) >= 16384 {
		return "", errors.New("HLS resource limit reached")
	}
	ext := strings.ToLower(path.Ext(u.Path))
	switch {
	case playlist:
		ext = ".m3u8"
	case ext == ".mp4" || ext == ".m4s" || ext == ".vtt" || ext == ".ts" || ext == ".aac":
	default:
		ext = ".ts"
	}
	p := fmt.Sprintf("%s/%d%s", m.prefix, len(m.paths), ext)
	m.paths[key] = p
	m.urls[p] = relayResource{url: u, playlist: playlist}
	return p, nil
}

func startRequest(ctx context.Context, client *http.Client, u *url.URL, span string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("invalid media request")
	}
	if span != "" {
		req.Header.Set("Range", span)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("approved media resource unavailable")
	}
	if (resp.StatusCode != http.StatusOK && (span == "" || resp.StatusCode != http.StatusPartialContent)) ||
		resp.Header.Get("Content-Encoding") != "" || !validMediaRange(resp, span) {
		resp.Body.Close()
		return nil, errors.New("invalid media response or byte range")
	}
	return resp, nil
}

func readPlaylist(body io.Reader) ([]hlsLine, MediaChoices, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxPlaylist+1))
	if err != nil {
		return nil, MediaChoices{}, errors.New("could not read HLS playlist")
	}
	return parseHLS(data)
}

func serveRelay(ctx context.Context, client *http.Client, upstream *url.URL, validate func(*url.URL) error, options MediaOptions) (string, func(), error) {
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	resp, err := startRequest(probe, client, upstream, "")
	if err != nil {
		cancel()
		return "", nil, err
	}
	buffer := bufio.NewReader(resp.Body)
	prefix, _ := buffer.Peek(12)
	isHLS := bytes.HasPrefix(prefix, []byte("#EXTM3U"))
	m := &mediaRelay{urls: map[string]relayResource{}, paths: map[string]string{}, prefix: "/" + rand.Text(),
		client: client, validate: validate}
	main := m.prefix + "/video.mp4"
	var initial []byte
	if isHLS {
		main = m.prefix + "/index.m3u8"
		lines, choices, parseErr := readPlaylist(buffer)
		resp.Body.Close()
		cancel()
		if parseErr != nil {
			return "", nil, parseErr
		}
		want := options.Height
		if options.Choose != nil && (len(choices.Heights) > 0 || len(choices.Audio) > 0 || len(choices.Subs) > 0) {
			want, err = options.Choose(choices)
			if err != nil {
				return "", nil, err
			}
		}
		m.height = preferredHeight(choices.Heights, want)
		initial, err = rewriteHLS(lines, resp.Request.URL, m.height, m.register)
		if err != nil {
			return "", nil, err
		}
	} else {
		kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		resp.Body.Close()
		cancel()
		if len(prefix) < 12 || string(prefix[4:8]) != "ftyp" ||
			(kind != "video/mp4" && kind != "application/octet-stream") || resp.ContentLength > maxMediaBytes {
			return "", nil, errors.New("expected progressive MP4 or an unencrypted HLS playlist")
		}
	}
	m.urls[main] = relayResource{url: upstream, playlist: isHLS, progressive: !isHLS}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	slots := make(chan struct{}, 8)
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, MaxHeaderBytes: 8 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.Host != listener.Addr().String() || r.URL.RawQuery != "" {
				http.NotFound(w, r)
				return
			}
			m.mu.Lock()
			resource, ok := m.urls[r.URL.Path]
			var first []byte
			if r.URL.Path == main {
				first, initial = initial, nil
			}
			m.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				http.Error(w, "Media connection limit reached", 503)
				return
			}
			if err := m.serve(w, r, resource, first); err != nil {
				if options.OnError != nil {
					options.OnError(err)
				}
				http.Error(w, err.Error(), 502)
			}
		})}
	stop := context.AfterFunc(ctx, func() { _ = server.Close(); _ = listener.Close() })
	go func() { _ = server.Serve(listener) }()
	return "http://" + listener.Addr().String() + main, func() { stop(); _ = server.Close(); _ = listener.Close() }, nil
}

func (m *mediaRelay) serve(w http.ResponseWriter, r *http.Request, resource relayResource, first []byte) error {
	span := r.Header.Get("Range")
	if span != "" && !byteRange.MatchString(span) {
		http.Error(w, "Unsupported byte range", 400)
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Hour)
	defer cancel()
	if resource.playlist {
		data := first
		if data == nil {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			resp, err := startRequest(ctx, m.client, resource.url, "")
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			lines, _, err := readPlaylist(resp.Body)
			if err != nil {
				return err
			}
			data, err = rewriteHLS(lines, resp.Request.URL, m.height, m.register)
			if err != nil {
				return err
			}
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write(data)
		return nil
	}
	var resp *http.Response
	var body *bufio.Reader
	var err error
	if resource.progressive {
		resp, body, err = mediaResponse(ctx, m.client, resource.url, span)
	} else {
		resp, err = startRequest(ctx, m.client, resource.url, span)
		if err == nil {
			body = bufio.NewReader(resp.Body)
		}
	}
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	kind, maxBytes := "video/mp4", int64(maxMediaBytes)
	if !resource.progressive {
		maxBytes = 128 << 20
		prefix, _ := body.Peek(189)
		switch {
		case bytes.HasPrefix(prefix, []byte("WEBVTT")):
			kind = "text/vtt"
		case len(prefix) > 188 && prefix[0] == 0x47 && prefix[188] == 0x47:
			kind = "video/mp2t"
		case len(prefix) >= 8 && (slices.Contains([]string{"ftyp", "styp", "moof", "moov", "sidx", "emsg"}, string(prefix[4:8]))):
		default:
			return errors.New("unsupported HLS segment format")
		}
	}
	if resp.ContentLength > maxBytes {
		return errors.New("media response exceeds limit")
	}
	for _, key := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if value := resp.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	w.Header().Set("Content-Type", kind)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(body, maxBytes))
	return nil
}
