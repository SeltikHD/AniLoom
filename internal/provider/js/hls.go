package js

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const maxPlaylist = 256 << 10

type MediaChoices struct {
	Heights []int
	Audio   []string
	Subs    []string
}

type MediaOptions struct {
	Height  int
	Choose  func(MediaChoices) (int, error)
	OnError func(error)
}

type hlsLine struct {
	text    string
	tag     string
	attrs   []hlsAttr
	uri     string
	height  int
	variant bool
}

type hlsAttr struct{ key, value string }

var tagPattern = regexp.MustCompile(`^#EXT[A-Z0-9-]{1,40}$`)

var attrPattern = regexp.MustCompile(`^([A-Z0-9-]+)=("[^"]*"|[^,"]+)(,|$)`)

func hlsAttrs(raw string, allowed []string) ([]hlsAttr, error) {
	var attrs []hlsAttr
	for raw != "" {
		m := attrPattern.FindStringSubmatch(raw)
		if m == nil || !slices.Contains(allowed, m[1]) || attr(attrs, m[1]) != "" {
			return nil, errors.New("unsupported or malformed HLS attributes")
		}
		attrs = append(attrs, hlsAttr{m[1], m[2]})
		raw = raw[len(m[0]):]
	}
	return attrs, nil
}

func attr(attrs []hlsAttr, key string) string {
	for _, a := range attrs {
		if a.key == key {
			return strings.Trim(a.value, `"`)
		}
	}
	return ""
}

var simpleHLSTags = []string{"#EXTINF", "#EXT-X-VERSION", "#EXT-X-TARGETDURATION", "#EXT-X-MEDIA-SEQUENCE",
	"#EXT-X-DISCONTINUITY-SEQUENCE", "#EXT-X-ENDLIST", "#EXT-X-PLAYLIST-TYPE", "#EXT-X-I-FRAMES-ONLY",
	"#EXT-X-INDEPENDENT-SEGMENTS", "#EXT-X-DISCONTINUITY", "#EXT-X-BYTERANGE", "#EXT-X-PROGRAM-DATE-TIME", "#EXT-X-GAP"}
var streamAttrs = []string{"BANDWIDTH", "AVERAGE-BANDWIDTH", "CODECS", "RESOLUTION", "FRAME-RATE", "HDCP-LEVEL",
	"AUDIO", "VIDEO", "SUBTITLES", "CLOSED-CAPTIONS", "VIDEO-RANGE", "SCORE"}
var renditionAttrs = []string{"TYPE", "URI", "GROUP-ID", "LANGUAGE", "ASSOC-LANGUAGE", "NAME", "DEFAULT",
	"AUTOSELECT", "FORCED", "INSTREAM-ID", "CHARACTERISTICS", "CHANNELS"}

func parseHLS(data []byte) ([]hlsLine, MediaChoices, error) {
	var choices MediaChoices
	if len(data) > maxPlaylist {
		return nil, choices, errors.New("HLS playlist exceeds limit")
	}
	lines := strings.Split(string(data), "\n")
	if strings.TrimSuffix(lines[0], "\r") != "#EXTM3U" {
		return nil, choices, errors.New("invalid HLS header")
	}
	var out []hlsLine
	resources := 0
	pending := false
	for _, raw := range lines[1:] {
		line := strings.TrimSpace(raw)
		if line == "" || (strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "#EXT")) {
			continue
		}
		if strings.ContainsAny(line, "\x00\r") || strings.Contains(line, "{$") {
			return nil, choices, errors.New("unsupported HLS control characters or variables")
		}
		if !strings.HasPrefix(line, "#") {
			resources++
			h := hlsLine{uri: line, variant: pending}
			if pending {
				h.height = out[len(out)-1].height
				pending = false
			}
			out = append(out, h)
			continue
		}
		if pending {
			return nil, choices, errors.New("missing HLS variant URL")
		}
		tag, val, _ := strings.Cut(line, ":")
		if !tagPattern.MatchString(tag) {
			return nil, choices, errors.New("invalid HLS tag")
		}
		var attrs []hlsAttr
		var err error
		switch tag {
		case "#EXT-X-STREAM-INF":
			attrs, err = hlsAttrs(val, streamAttrs)
		case "#EXT-X-MEDIA":
			attrs, err = hlsAttrs(val, renditionAttrs)
		case "#EXT-X-MAP":
			attrs, err = hlsAttrs(val, []string{"URI", "BYTERANGE"})
			if attr(attrs, "URI") == "" {
				return nil, choices, errors.New("missing HLS initialization URL")
			}
		case "#EXT-X-KEY", "#EXT-X-SESSION-KEY":
			if tag == "#EXT-X-KEY" && val == "METHOD=NONE" {
				continue
			}
			return nil, choices, errors.New("encrypted HLS is unsupported")
		default:
			if !slices.Contains(simpleHLSTags, tag) {
				return nil, choices, fmt.Errorf("unsupported HLS tag %q", tag)
			}
		}
		if err != nil {
			return nil, choices, err
		}
		h := hlsLine{text: line, tag: tag, attrs: attrs}
		if tag == "#EXT-X-STREAM-INF" {
			pending = true
			_, height, _ := strings.Cut(attr(attrs, "RESOLUTION"), "x")
			h.height, _ = strconv.Atoi(height)
			if h.height > 0 && !slices.Contains(choices.Heights, h.height) {
				choices.Heights = append(choices.Heights, h.height)
			}
		}
		if tag == "#EXT-X-MEDIA" {
			language := attr(attrs, "LANGUAGE")
			if language != "" {
				switch attr(attrs, "TYPE") {
				case "AUDIO":
					if !slices.Contains(choices.Audio, language) {
						choices.Audio = append(choices.Audio, language)
					}
				case "SUBTITLES":
					if !slices.Contains(choices.Subs, language) {
						choices.Subs = append(choices.Subs, language)
					}
				}
			}
		}
		out = append(out, h)
	}
	if pending || resources == 0 {
		return nil, choices, errors.New("incomplete HLS playlist")
	}
	slices.Sort(choices.Heights)
	return out, choices, nil
}

func preferredHeight(heights []int, want int) int {
	if want <= 0 || len(heights) == 0 {
		return 0
	}
	match := heights[0]
	for _, h := range heights {
		if h > want {
			break
		}
		match = h
	}
	return match
}

func rewriteHLS(lines []hlsLine, base *url.URL, height int, register func(*url.URL, bool) (string, error)) ([]byte, error) {
	var result strings.Builder
	result.WriteString("#EXTM3U\n")
	rewrite := func(raw string, playlist bool) (string, error) {
		u, err := base.Parse(raw)
		if err != nil || u.Fragment != "" || strings.Contains(raw, "\\") || (base.Scheme == "https" && u.Scheme != "https") {
			return "", errors.New("invalid HLS resource reference")
		}
		return register(u, playlist)
	}
	for _, line := range lines {
		if height > 0 && (line.variant || line.tag == "#EXT-X-STREAM-INF") && line.height != height {
			continue
		}
		switch {
		case line.uri != "":
			path, err := rewrite(line.uri, line.variant)
			if err != nil {
				return nil, err
			}
			result.WriteString(path)
		case line.attrs != nil:
			result.WriteString(line.tag + ":")
			for i, a := range line.attrs {
				if i > 0 {
					result.WriteByte(',')
				}
				if a.key == "URI" {
					if len(a.value) < 2 || !strings.HasPrefix(a.value, `"`) {
						return nil, errors.New("HLS resource URL must be quoted")
					}
					path, err := rewrite(strings.Trim(a.value, `"`), line.tag == "#EXT-X-MEDIA")
					if err != nil {
						return nil, err
					}
					a.value = `"` + path + `"`
				}
				result.WriteString(a.key + "=" + a.value)
			}
		default:
			result.WriteString(line.text)
		}
		result.WriteByte('\n')
	}
	if result.Len() > 2*maxPlaylist {
		return nil, errors.New("rewritten HLS playlist exceeds limit")
	}
	return []byte(result.String()), nil
}
