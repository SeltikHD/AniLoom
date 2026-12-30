// Package js runs approved local SDK packages in disposable Goja workers.
package js

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"aniloom.local/aniloom/internal/provider"
	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	"unicode"
)

const WorkerArg = "--internal-provider-worker"

const deadline = 3 * time.Second

var workerSlots = make(chan struct{}, 3)

type request struct {
	Manifest provider.Manifest
	Script   string
	Method   string
	Args     []any
}

type response struct {
	Result json.RawMessage
	Error  *Failure
}

type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Failure) Error() string {
	return e.Code + ": " + strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, e.Message)
}

type cappedBuffer struct{ bytes.Buffer }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if len(p) > limit+4096-b.Len() {
		return 0, errors.New("worker output exceeded limit")
	}
	return b.Buffer.Write(p)
}

func work(ctx context.Context, req request) (response, error) {
	exe, err := os.Executable()
	if err != nil {
		return response{}, err
	}
	select {
	case workerSlots <- struct{}{}:
		defer func() { <-workerSlots }()
	case <-ctx.Done():
		return response{}, ctx.Err()
	}
	input, err := json.Marshal(req)
	if err != nil {
		return response{}, err
	}
	cmd := exec.CommandContext(ctx, exe, WorkerArg)
	cmd.Env = []string{}
	cmd.Stdin = bytes.NewReader(input)
	var output cappedBuffer
	cmd.Stdout = &output
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return response{}, ctx.Err()
		}
		return response{}, &Failure{"worker", "provider process exited without a valid result"}
	}
	var reply response
	if err := json.Unmarshal(output.Bytes(), &reply); err != nil {
		return response{}, &Failure{"worker", "invalid worker response"}
	}
	return reply, nil
}

// ServeWorker is entered before normal CLI startup. It handles one request.
func ServeWorker(in io.Reader, out io.Writer) error {
	debug.SetMemoryLimit(64 << 20)
	debug.SetMaxStack(8 << 20)
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	const maxRequest = 4 << 20 // includes JSON escaping of the bounded source
	data, err := io.ReadAll(io.LimitReader(in, maxRequest+1))
	if err != nil || len(data) > maxRequest {
		return errors.New("invalid worker request")
	}
	var req request
	if err := json.Unmarshal(data, &req); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(evaluate(ctx, req))
}

func evaluate(ctx context.Context, req request) (reply response) {
	fail := func(code, message string) response {
		if ctx.Err() != nil {
			return response{Error: &Failure{"timeout", ctx.Err().Error()}}
		}
		return response{Error: &Failure{code, strings.ToValidUTF8(message[:min(512, len(message))], "�")}}
	}
	// JS getters and conversions invoked from Go can also throw.
	defer func() {
		if x := recover(); x != nil {
			reply = fail("execution", "provider raised an exception while reading its result")
		}
	}()
	vm := goja.New()
	vm.SetMaxCallStackSize(128)
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	stop := context.AfterFunc(ctx, func() { vm.Interrupt("provider deadline reached") })
	defer stop()
	encode, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("stringify"))
	parse, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("parse"))
	host := vm.NewObject()
	origins := req.Manifest.NetworkOrigins
	if slices.Contains(req.Manifest.Permissions, "network") {
		transport := &http.Transport{DialContext: dialPublic, MaxResponseHeaderBytes: 32 << 10}
		defer transport.CloseIdleConnections()
		client := &http.Client{Transport: transport, CheckRedirect: redirectPolicy(origins)}
		calls := 0
		_ = host.Set("get", func(url string) string {
			calls++
			if calls > 4 {
				panic(vm.NewTypeError("HTTP request limit reached"))
			}
			body, err := fetch(ctx, client, url, origins)
			if err != nil {
				panic(vm.NewTypeError("%s", err.Error()))
			}
			return body
		})
	}
	_ = vm.Set("host", host)
	if _, err := vm.RunString(req.Script); err != nil {
		return fail("initialization", err.Error())
	}
	if init, ok := goja.AssertFunction(vm.Get("initialize")); ok {
		if _, err := init(goja.Undefined()); err != nil {
			return fail("initialization", err.Error())
		}
	}
	method, ok := goja.AssertFunction(vm.Get(req.Method))
	if !ok {
		return fail("unsupported", req.Method+" is unavailable")
	}
	args := make([]goja.Value, 0, len(req.Args))
	for _, arg := range req.Args {
		data, err := json.Marshal(arg)
		if err != nil {
			return fail("input", err.Error())
		}
		val, err := parse(goja.Undefined(), vm.ToValue(string(data)))
		if err != nil {
			return fail("input", err.Error())
		}
		args = append(args, val)
	}
	val, err := method(goja.Undefined(), args...)
	if err != nil {
		return fail("execution", err.Error())
	}
	jsonValue, err := encode(goja.Undefined(), val)
	if err != nil {
		return fail("response", err.Error())
	}
	if goja.IsUndefined(jsonValue) {
		return fail("response", "expected a JSON result")
	}
	data := jsonValue.String()
	if len(data) > limit {
		return fail("response", "provider result exceeds 256 KiB")
	}
	return response{Result: json.RawMessage(data)}
}

type Package struct {
	Store provider.Store
	Info  provider.Metadata
}

func (p Package) Metadata() provider.Metadata { return p.Info }

func (p Package) call(ctx context.Context, method string, into any, args ...any) (provider.Manifest, error) {
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	m, script, err := p.Store.ApprovedCode(p.Info.ID)
	if err != nil {
		return m, err
	}
	reply, err := work(ctx, request{m, script, method, args})
	if err != nil {
		return m, err
	}
	if reply.Error != nil {
		if reply.Error.Code == "unsupported" {
			return m, provider.ErrUnsupported
		}
		return m, reply.Error
	}
	if err := json.Unmarshal(reply.Result, into); err != nil {
		return m, &Failure{"response", err.Error()}
	}
	return m, nil
}

func (p Package) Search(ctx context.Context, query string) ([]provider.Anime, error) {
	var rows []provider.Anime
	_, err := p.call(ctx, "search", &rows, query)
	if len(rows) > 100 {
		return nil, &Failure{"response", "too many titles"}
	}
	for _, row := range rows {
		if row.ID == "" || row.Title == "" || len(row.ID) > 512 {
			return nil, &Failure{"response", "invalid title identity"}
		}
	}
	return rows, err
}

func (p Package) Details(ctx context.Context, id string) (provider.Anime, error) {
	var row provider.Anime
	_, err := p.call(ctx, "details", &row, id)
	if err == nil && (row.ID != id || row.Title == "") {
		err = &Failure{"response", "invalid title details"}
	}
	return row, err
}

func (p Package) Episodes(ctx context.Context, query provider.EpisodeQuery) ([]provider.Episode, error) {
	var rows []provider.Episode
	_, err := p.call(ctx, "episodes", &rows, query)
	if len(rows) > 1000 {
		return nil, &Failure{"response", "too many episodes"}
	}
	for _, row := range rows {
		if row.ID == "" || row.Number < 1 || len(row.ID) > 512 {
			return nil, &Failure{"response", "invalid episode identity"}
		}
	}
	return rows, err
}

func (p Package) Resolve(ctx context.Context, query provider.EpisodeQuery, episode string) (provider.Playback, error) {
	var playback provider.Playback
	m, err := p.call(ctx, "resolve", &playback, query, episode)
	if err != nil {
		return playback, err
	}
	switch playback.Type {
	case provider.ExternalURL:
		if !slices.Contains(m.Capabilities, provider.BrowserPlayback) {
			return playback, provider.ErrUnsupported
		}
	case provider.AuthorizedStream:
		if !slices.Contains(m.Capabilities, provider.DirectStream) {
			return playback, provider.ErrUnsupported
		}
	default:
		return playback, provider.ErrUnsupported
	}
	if _, err := allowedURL(playback.Target, m.PlaybackOrigins); err != nil {
		return playback, &Failure{"playback", err.Error()}
	}
	return playback, nil
}

func (p Package) Seasons(ctx context.Context, id string) ([]provider.Season, error) {
	var rows []provider.Season
	_, err := p.call(ctx, "seasons", &rows, id)
	return rows, err
}

func (p Package) Health(ctx context.Context) error {
	var healthy bool
	_, err := p.call(ctx, "health", &healthy)
	if err == nil && !healthy {
		return fmt.Errorf("provider reported unavailable")
	}
	return err
}

func (p Package) CheckBrowserTarget(ctx context.Context, target string) error {
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	m, _, err := p.Store.ApprovedCode(p.Info.ID)
	if err != nil {
		return err
	}
	u, err := allowedURL(target, m.PlaybackOrigins)
	if err != nil {
		return err
	}
	_, err = publicAddresses(ctx, u.Hostname())
	return err
}
