package js

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"aniloom.local/aniloom/internal/provider"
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

// GuardStream exposes one approved progressive MP4 on a disposable loopback
// endpoint. The player never receives the upstream URL or response headers
// that could cause it to navigate elsewhere.
func (p Package) GuardStream(ctx context.Context, target string) (string, func(), error) {
	m, _, err := p.Store.ApprovedCode(p.Info.ID)
	if err != nil {
		return "", nil, err
	}
	u, err := checkedURL(target, m.PlaybackOrigins, true)
	if err != nil {
		return "", nil, err
	}
	transport := &http.Transport{DialContext: dialPublic, ResponseHeaderTimeout: 8 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 32 << 10, DisableCompression: true}
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 || (via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https") {
			return errors.New("media redirect rejected")
		}
		_, err := checkedURL(req.URL.String(), m.PlaybackOrigins, true)
		return err
	}}
	endpoint, closeProxy, err := serveMedia(ctx, client, u)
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

func serveMedia(ctx context.Context, client *http.Client, upstream *url.URL) (string, func(), error) {
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	resp, _, err := mediaResponse(probe, client, upstream, "bytes=0-63")
	cancel()
	if err != nil {
		return "", nil, err
	}
	resp.Body.Close()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	path := "/" + rand.Text() + "/video.mp4"
	slots := make(chan struct{}, 2)
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, MaxHeaderBytes: 8 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.Host != listener.Addr().String() || r.URL.Path != path || r.URL.RawQuery != "" {
				http.NotFound(w, r)
				return
			}
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				http.Error(w, "Media connection limit reached", http.StatusServiceUnavailable)
				return
			}
			span := r.Header.Get("Range")
			if span != "" && !byteRange.MatchString(span) {
				http.Error(w, "Unsupported byte range", http.StatusBadRequest)
				return
			}
			request, cancel := context.WithTimeout(r.Context(), 2*time.Hour)
			defer cancel()
			resp, body, err := mediaResponse(request, client, upstream, span)
			if err != nil {
				http.Error(w, "Media rejected or unavailable", http.StatusBadGateway)
				return
			}
			defer resp.Body.Close()
			for _, key := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
				if value := resp.Header.Get(key); value != "" {
					w.Header().Set(key, value)
				}
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.WriteHeader(resp.StatusCode)
			_, _ = io.Copy(w, io.LimitReader(body, maxMediaBytes))
		})}
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	go func() { _ = server.Serve(listener) }()
	return "http://" + listener.Addr().String() + path, func() { stop(); _ = server.Close(); _ = listener.Close() }, nil
}

var _ provider.Provider = Package{}
