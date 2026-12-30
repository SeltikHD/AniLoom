// Package repository handles explicitly configured HTTPS provider indexes and
// checksum-verified packages. It never executes provider code.
package repository

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/SeltikHD/AniLoom/internal/provider"
	providerjs "github.com/SeltikHD/AniLoom/internal/provider/js"
)

const indexLimit = 256 << 10
const packageLimit = 1 << 20

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,47}$`)

type Record struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version"`
	SDKVersion  int      `json:"sdk_version"`
	Author      string   `json:"author"`
	Permissions []string `json:"permissions"`
	PackageURL  string   `json:"package_url"`
	SHA256      string   `json:"sha256"`
}

type Index struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Version   int      `json:"version"`
	Providers []Record `json:"providers"`
}

type Snapshot struct {
	URL string `json:"url"`
	Index
}

type Catalog struct {
	Store provider.Store
}

func (c Catalog) directory() string { return filepath.Join(c.Store.Dir, ".repositories") }

func httpsURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("expected an HTTPS repository URL")
	}
	return u, nil
}

func download(ctx context.Context, client *http.Client, u *url.URL, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("repository download rejected or unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("repository returned HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if int64(len(data)) > maxBytes {
		return nil, errors.New("repository response exceeds size limit")
	}
	return data, err
}

func (s *Snapshot) validate() error {
	base, err := httpsURL(s.URL)
	if err != nil {
		return err
	}
	if !idPattern.MatchString(s.ID) || s.Version != 1 || strings.TrimSpace(s.Name) == "" || len(s.Providers) > 200 {
		return errors.New("invalid repository index")
	}
	seen := map[string]bool{}
	for _, entry := range s.Providers {
		sum, err := hex.DecodeString(entry.SHA256)
		if !idPattern.MatchString(entry.ID) || seen[entry.ID] || err != nil || len(sum) != sha256.Size ||
			entry.Version == "" || entry.SDKVersion < 1 || entry.Name == "" || entry.Author == "" {
			return fmt.Errorf("invalid repository entry %q", entry.ID)
		}
		seen[entry.ID] = true
		if _, err := packageURL(base, entry.PackageURL); err != nil {
			return err
		}
	}
	return nil
}

func packageURL(base *url.URL, raw string) (*url.URL, error) {
	ref, err := url.Parse(raw)
	if err != nil || raw == "" {
		return nil, errors.New("invalid package URL")
	}
	u, err := httpsURL(base.ResolveReference(ref).String())
	if err != nil || u.Host != base.Host {
		return nil, errors.New("package URL must use the repository HTTPS origin")
	}
	return u, nil
}

func (c Catalog) fetch(ctx context.Context, raw string) (Snapshot, error) {
	u, err := httpsURL(raw)
	if err != nil {
		return Snapshot{}, err
	}
	data, err := download(ctx, providerjs.RepositoryClient("https://"+u.Host), u, indexLimit)
	if err != nil {
		return Snapshot{}, err
	}
	s := Snapshot{URL: raw}
	if err := json.Unmarshal(data, &s.Index); err != nil {
		return s, errors.New("invalid repository JSON")
	}
	return s, s.validate()
}

func (c Catalog) save(s Snapshot) error {
	if err := os.MkdirAll(c.directory(), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(c.directory(), ".index-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(s)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(c.directory(), s.ID+".json"))
}

func (c Catalog) Add(ctx context.Context, raw string) error {
	s, err := c.fetch(ctx, raw)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(c.directory(), s.ID+".json")); !errors.Is(err, os.ErrNotExist) {
		return errors.New("repository ID already configured or unavailable")
	}
	return c.save(s)
}

func (c Catalog) Remove(id string) error {
	if !idPattern.MatchString(id) {
		return errors.New("invalid repository ID")
	}
	return os.Remove(filepath.Join(c.directory(), id+".json"))
}

func (c Catalog) List() ([]Snapshot, error) {
	entries, err := os.ReadDir(c.directory())
	if errors.Is(err, os.ErrNotExist) {
		return []Snapshot{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Snapshot
	for _, entry := range entries {
		if entry.Type() != 0 || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		f, err := os.Open(filepath.Join(c.directory(), entry.Name()))
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, indexLimit+8193))
		f.Close()
		var s Snapshot
		if err != nil || len(data) > indexLimit+8192 || json.Unmarshal(data, &s) != nil ||
			s.ID+".json" != entry.Name() || s.validate() != nil {
			return nil, fmt.Errorf("invalid cached repository %q", entry.Name())
		}
		out = append(out, s)
	}
	return out, nil
}

func (c Catalog) Refresh(ctx context.Context) error {
	list, err := c.List()
	if err != nil {
		return err
	}
	var failures []error
	for _, old := range list {
		s, err := c.fetch(ctx, old.URL)
		if err == nil && s.ID != old.ID {
			err = errors.New("repository ID changed")
		}
		if err == nil {
			err = c.save(s)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", old.ID, err))
		}
	}
	return errors.Join(failures...)
}

func (c Catalog) Install(ctx context.Context, id string, update bool) (provider.Manifest, error) {
	list, err := c.List()
	if err != nil {
		return provider.Manifest{}, err
	}
	var repository string
	if update {
		installed, err := c.Store.Info(id)
		if err != nil {
			return provider.Manifest{}, err
		}
		repository = installed.Repository
		if repository == "" {
			return provider.Manifest{}, errors.New("local packages have no repository update")
		}
	}
	var chosen Snapshot
	var record Record
	for _, s := range list {
		if repository != "" && s.ID != repository {
			continue
		}
		for _, entry := range s.Providers {
			if entry.ID != id && s.ID+"/"+entry.ID != id {
				continue
			}
			if chosen.ID != "" {
				return provider.Manifest{}, errors.New("provider ID is ambiguous; use REPOSITORY/ID")
			}
			chosen, record = s, entry
		}
	}
	if chosen.ID == "" {
		return provider.Manifest{}, errors.New("provider is absent from configured indexes")
	}
	if record.SDKVersion != provider.SDKVersion {
		return provider.Manifest{}, errors.New("provider SDK version is unsupported")
	}
	base, _ := httpsURL(chosen.URL)
	u, err := packageURL(base, record.PackageURL)
	if err != nil {
		return provider.Manifest{}, err
	}
	data, err := download(ctx, providerjs.RepositoryClient("https://"+base.Host), u, packageLimit)
	if err != nil {
		return provider.Manifest{}, err
	}
	return c.installBytes(record, chosen.ID, data, update)
}

func (c Catalog) installBytes(entry Record, source string, data []byte, update bool) (provider.Manifest, error) {
	digest := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(digest[:]), entry.SHA256) {
		return provider.Manifest{}, errors.New("provider package checksum mismatch")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > 3 {
		return provider.Manifest{}, errors.New("expected a ZIP with manifest, entry script, and optional README")
	}
	files := map[string][]byte{}
	for _, file := range z.File {
		if filepath.Base(file.Name) != file.Name || strings.ContainsAny(file.Name, "/\\:") ||
			!file.Mode().IsRegular() || file.UncompressedSize64 > 512<<10 || files[file.Name] != nil {
			return provider.Manifest{}, errors.New("unsafe or oversized provider ZIP entry")
		}
		r, err := file.Open()
		if err != nil {
			return provider.Manifest{}, err
		}
		body, err := io.ReadAll(io.LimitReader(r, (512<<10)+1))
		r.Close()
		if err != nil || len(body) > 512<<10 {
			return provider.Manifest{}, errors.New("invalid or oversized ZIP entry")
		}
		files[file.Name] = body
	}
	m, err := provider.ParseManifest(files["manifest.json"])
	if err != nil {
		return m, err
	}
	if m.ID != entry.ID || m.Version != entry.Version || m.SDKVersion != entry.SDKVersion ||
		!slices.Equal(m.Permissions, entry.Permissions) || len(files[m.EntryPoint]) == 0 {
		return m, errors.New("package manifest does not match repository entry")
	}
	dir, err := os.MkdirTemp("", "aniloom-package-")
	if err != nil {
		return m, err
	}
	defer os.RemoveAll(dir)
	for name, body := range files {
		if name != "manifest.json" && name != "README.md" && name != m.EntryPoint {
			return m, errors.New("unexpected provider ZIP file")
		}
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			return m, err
		}
	}
	return c.Store.InstallRemote(dir, source, update)
}
