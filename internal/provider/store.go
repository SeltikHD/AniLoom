package provider

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	manifestLimit = 32 << 10
	entryLimit    = 512 << 10
	readmeLimit   = 64 << 10
	approvalFile  = ".approved"
)

type Store struct {
	Dir      string
	Reserved map[string]bool
}

type Installed struct {
	Manifest
	Approved         bool   `json:"approved"`
	ApprovalRequired bool   `json:"approval_required"`
	Priority         int    `json:"priority"`
	Fingerprint      string `json:"fingerprint"`
	Repository       string `json:"repository,omitempty"`
}

type bundle struct {
	manifest Manifest
	metadata []byte
	script   []byte
	readme   []byte
}

func readRegular(root *os.Root, name string, limit int64) ([]byte, error) {
	stat, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > limit {
		return nil, fmt.Errorf("%s must be a regular file of at most %d bytes", name, limit)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(stat, opened) {
		return nil, fmt.Errorf("%s changed while opening", name)
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", name, limit)
	}
	return data, err
}

func readBundle(root *os.Root) (bundle, error) {
	var b bundle
	var err error
	b.metadata, err = readRegular(root, "manifest.json", manifestLimit)
	if err != nil {
		return b, err
	}
	b.manifest, err = ParseManifest(b.metadata)
	if err != nil {
		return b, err
	}
	b.script, err = readRegular(root, b.manifest.EntryPoint, entryLimit)
	if err != nil {
		return b, err
	}
	if len(strings.TrimSpace(string(b.script))) == 0 {
		return b, errors.New("provider entry point is empty")
	}
	b.readme, err = readRegular(root, "README.md", readmeLimit)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return b, err
}

func (b bundle) fingerprint() string {
	manifest := sha256.Sum256(b.metadata)
	script := sha256.Sum256(b.script)
	return hex.EncodeToString(manifest[:]) + hex.EncodeToString(script[:])
}

func (s Store) Add(path string) (Manifest, error) {
	if strings.Contains(path, "://") {
		return Manifest{}, errors.New("remote installation is unavailable; provide a reviewed local package directory")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return Manifest{}, err
	}
	defer root.Close()

	b, err := readBundle(root)
	if err != nil {
		return Manifest{}, err
	}
	return s.install(b, "", false)
}

func (s Store) InstallRemote(path, repository string, update bool) (Manifest, error) {
	if !validID(repository) {
		return Manifest{}, errors.New("invalid repository ID")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return Manifest{}, err
	}
	defer root.Close()
	b, err := readBundle(root)
	if err != nil {
		return Manifest{}, err
	}
	return s.install(b, repository, update)
}

func (s Store) install(b bundle, repository string, update bool) (Manifest, error) {
	if s.Reserved[b.manifest.ID] {
		return Manifest{}, fmt.Errorf("provider ID %q is reserved", b.manifest.ID)
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return Manifest{}, err
	}
	unlock, err := lockPackage(s.Dir, b.manifest.ID)
	if err != nil {
		return Manifest{}, err
	}
	defer unlock()
	stage, err := os.MkdirTemp(s.Dir, ".install-")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(stage)
	files := map[string][]byte{"manifest.json": b.metadata, b.manifest.EntryPoint: b.script}
	if b.readme != nil {
		files["README.md"] = b.readme
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(stage, name), data, 0o600); err != nil {
			return Manifest{}, err
		}
	}
	destination := filepath.Join(s.Dir, b.manifest.ID)
	if repository != "" {
		if err := os.WriteFile(filepath.Join(stage, ".repository"), []byte(repository), 0o600); err != nil {
			return Manifest{}, err
		}
	}
	if update {
		current, err := s.Info(b.manifest.ID)
		if err != nil {
			return Manifest{}, err
		}
		if current.Repository == "" || current.Repository != repository {
			return Manifest{}, errors.New("installed package belongs to a different source")
		}
		if current.Fingerprint == b.fingerprint() {
			return b.manifest, nil
		}
		if current.Priority != 0 {
			if err := os.WriteFile(filepath.Join(stage, ".priority"), []byte(strconv.Itoa(current.Priority)), 0o600); err != nil {
				return Manifest{}, err
			}
		}
		if err := exchangePackage(stage, destination); err != nil {
			return Manifest{}, fmt.Errorf("replace provider package: %w", err)
		}
		return b.manifest, nil
	}
	if _, err := os.Lstat(destination); err == nil {
		return Manifest{}, fmt.Errorf("provider %q is already installed", b.manifest.ID)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, err
	}
	// A concurrent install publishes a nonempty directory, which cannot be replaced.
	if err := os.Rename(stage, destination); err != nil {
		return Manifest{}, fmt.Errorf("install provider %q: %w", b.manifest.ID, err)
	}
	return b.manifest, nil
}

func (s Store) IDs() ([]string, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, entry := range entries {
		if validID(entry.Name()) {
			ids = append(ids, entry.Name())
		}
	}
	return ids, nil
}

func (s Store) open(id string) (*os.Root, error) {
	if !validID(id) || s.Reserved[id] {
		return nil, fmt.Errorf("invalid installed provider ID %q", id)
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	stat, err := root.Lstat(id)
	if err != nil {
		return nil, err
	}
	if !stat.IsDir() {
		return nil, fmt.Errorf("provider %q must be a directory", id)
	}
	return root.OpenRoot(id)
}

func loadInstalled(root *os.Root, id string) (bundle, error) {
	b, err := readBundle(root)
	if err == nil && b.manifest.ID != id {
		err = fmt.Errorf("manifest ID %q does not match installed ID %q", b.manifest.ID, id)
	}
	return b, err
}

func (s Store) Info(id string) (Installed, error) {
	root, err := s.open(id)
	if err != nil {
		return Installed{}, err
	}
	defer root.Close()
	b, err := loadInstalled(root, id)
	if err != nil {
		return Installed{}, err
	}
	stamp, err := readRegular(root, approvalFile, 128)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Installed{}, err
	}
	approved := string(stamp) == b.fingerprint()
	data, priorityErr := readRegular(root, ".priority", 8)
	if priorityErr != nil && !errors.Is(priorityErr, fs.ErrNotExist) {
		return Installed{}, priorityErr
	}
	priority, _ := strconv.Atoi(string(data))
	repository, err := installedRepository(root)
	if err != nil {
		return Installed{}, err
	}
	return Installed{Manifest: b.manifest, Approved: approved, ApprovalRequired: len(stamp) > 0 && !approved,
		Priority: priority, Fingerprint: b.fingerprint(), Repository: repository}, nil
}

func (s Store) Approve(id string) error {
	root, err := s.open(id)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := checkRemotePlatform(root); err != nil {
		return err
	}
	b, err := loadInstalled(root, id)
	if err != nil {
		return err
	}
	return writeSetting(root, approvalFile, b.fingerprint())
}

// ApproveReviewed binds a TUI confirmation to the displayed version of the package.
func (s Store) ApproveReviewed(id, fingerprint string) error {
	root, err := s.open(id)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := checkRemotePlatform(root); err != nil {
		return err
	}
	b, err := loadInstalled(root, id)
	if err != nil {
		return err
	}
	if b.fingerprint() != fingerprint {
		return errors.New("package changed; review the manifest again")
	}
	return writeSetting(root, approvalFile, fingerprint)
}

func (s Store) SetPriority(id string, priority int) error {
	if priority < -99 || priority > 99 {
		return errors.New("priority must be between -99 and 99")
	}
	root, err := s.open(id)
	if err != nil {
		return err
	}
	defer root.Close()
	return writeSetting(root, ".priority", strconv.Itoa(priority))
}

func writeSetting(root *os.Root, name, value string) error {
	stage := ".setting-" + rand.Text()
	f, err := root.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(stage)
	_, err = f.WriteString(value)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return root.Rename(stage, name)
}

func (s Store) Disable(id string) error {
	root, err := s.open(id)
	if err != nil {
		return err
	}
	defer root.Close()
	err = root.Remove(approvalFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (s Store) Remove(id string) error {
	if !validID(id) || s.Reserved[id] {
		return fmt.Errorf("invalid installed provider ID %q", id)
	}
	unlock, err := lockPackage(s.Dir, id)
	if err != nil {
		return err
	}
	defer unlock()
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Lstat(id); err != nil {
		return err
	}
	return root.RemoveAll(id)
}

// ApprovedCode returns only the bytes covered by the current approval. Calling
// it for each operation makes edits and revocation effective in an open UI.
func (s Store) ApprovedCode(id string) (Manifest, string, error) {
	root, err := s.open(id)
	if err != nil {
		return Manifest{}, "", err
	}
	defer root.Close()
	if err := checkRemotePlatform(root); err != nil {
		return Manifest{}, "", err
	}
	b, err := loadInstalled(root, id)
	if err != nil {
		return Manifest{}, "", err
	}
	stamp, err := readRegular(root, approvalFile, 128)
	if err != nil || string(stamp) != b.fingerprint() {
		return Manifest{}, "", errors.New("provider is disabled or its code requires approval")
	}
	return b.manifest, string(b.script), nil
}

func installedRepository(root *os.Root) (string, error) {
	data, err := readRegular(root, ".repository", 48)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	id := string(data)
	if !validID(id) {
		return "", errors.New("invalid installed repository marker")
	}
	return id, nil
}

func checkRemotePlatform(root *os.Root) error {
	repository, err := installedRepository(root)
	if err != nil {
		return err
	}
	if repository != "" && runtime.GOOS != "linux" {
		return errors.New("remote providers require Linux worker isolation")
	}
	return nil
}
