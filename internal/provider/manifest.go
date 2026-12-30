package provider

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const SDKVersion = 1

type Manifest struct {
	Metadata
	Version         string   `json:"version"`
	SDKVersion      int      `json:"sdk_version"`
	Description     string   `json:"description"`
	Author          string   `json:"author"`
	Permissions     []string `json:"permissions"`
	NetworkOrigins  []string `json:"network_origins"`
	PlaybackOrigins []string `json:"playback_origins,omitempty"`
	EntryPoint      string   `json:"entry_point"`
}

var (
	idPattern       = regexp.MustCompile(`^[a-z][a-z0-9-]{1,47}$`)
	versionPattern  = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	entryPattern    = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,48}\.js$`)
	languagePattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)
)

func validID(id string) bool {
	if !idPattern.MatchString(id) {
		return false
	}
	switch id {
	case "con", "prn", "aux", "nul", "com0", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
		"lpt0", "lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9":
		return false
	}
	return true
}

func ParseManifest(data []byte) (Manifest, error) {
	var m Manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return m, fmt.Errorf("parse manifest: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return m, errors.New("manifest must contain one JSON object")
	}
	if !validID(m.ID) || !versionPattern.MatchString(m.Version) || m.SDKVersion != SDKVersion {
		return m, fmt.Errorf("invalid provider id, version, or sdk_version (supported SDK: %d)", SDKVersion)
	}
	if !entryPattern.MatchString(m.EntryPoint) {
		return m, errors.New("entry_point must be a JavaScript filename at the package root")
	}
	for _, value := range []string{m.Name, m.Description, m.Author} {
		if strings.TrimSpace(value) == "" {
			return m, errors.New("name, description, and author are required")
		}
	}
	for _, language := range m.Languages {
		if !languagePattern.MatchString(language) {
			return m, fmt.Errorf("invalid language %q", language)
		}
	}
	caps := make(map[Capability]bool)
	for _, c := range m.Capabilities {
		switch c {
		case MetadataOnly, DirectStream, BrowserPlayback, Seasons, LanguageSelection:
		default:
			return m, fmt.Errorf("unsupported external provider capability %q", c)
		}
		if caps[c] {
			return m, fmt.Errorf("duplicate capability %q", c)
		}
		caps[c] = true
	}
	playable := caps[DirectStream] || caps[BrowserPlayback]
	if playable == caps[MetadataOnly] {
		return m, errors.New("declare metadata-only or at least one playback capability")
	}
	if caps[LanguageSelection] && len(m.Languages) == 0 {
		return m, errors.New("language-selection requires declared languages")
	}
	for _, permission := range m.Permissions {
		if permission != "network" || len(m.Permissions) != 1 {
			return m, fmt.Errorf("unsupported or repeated permission %q", permission)
		}
	}
	if (len(m.Permissions) == 0) != (len(m.NetworkOrigins) == 0) {
		return m, errors.New("network permission and allowed origins must be declared together")
	}
	for _, origin := range append(append([]string{}, m.NetworkOrigins...), m.PlaybackOrigins...) {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && caps[DirectStream] && !slices.Contains(m.NetworkOrigins, origin))) || u.Hostname() == "" || u.User != nil ||
			strings.Contains(u.Host, "*") || origin != u.Scheme+"://"+u.Host {
			return m, fmt.Errorf("invalid network or playback origin %q", origin)
		}
	}
	return m, nil
}
