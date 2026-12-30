package js

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestHLSMasterRewritesRenditionsAndSelectsQuality(t *testing.T) {
	data := []byte(`#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Japanese",LANGUAGE="ja",URI="../ja.m3u8"
#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="Portuguese, Brazil",LANGUAGE="pt-BR",URI="https://cdn.example/subs.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=3000000,RESOLUTION=1920x1080,AUDIO="audio",SUBTITLES="subs"
hd.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=900000,RESOLUTION=1280x720,AUDIO="audio",SUBTITLES="subs"
sd.m3u8
`)
	lines, choices, err := parseHLS(data)
	if err != nil || len(choices.Heights) != 2 || len(choices.Audio) != 1 || choices.Audio[0] != "ja" || choices.Subs[0] != "pt-BR" {
		t.Fatalf("%+v %v", choices, err)
	}
	base, _ := url.Parse("https://cdn.example/path/main.m3u8")
	var refs []string
	output, err := rewriteHLS(lines, base, preferredHeight(choices.Heights, 900), func(u *url.URL, playlist bool) (string, error) {
		if !playlist {
			t.Error("media reference should be a playlist")
		}
		refs = append(refs, u.Path)
		return "/relay" + u.Path, nil
	})
	if err != nil || len(refs) != 3 || refs[0] != "/ja.m3u8" || refs[2] != "/path/sd.m3u8" ||
		strings.Contains(string(output), "https://") || strings.Contains(string(output), "hd.m3u8") {
		t.Fatalf("rewrite: %s, %v, %v", output, refs, err)
	}
}

func TestHLSMapsRangesAndRejectsUnsafeReferences(t *testing.T) {
	base, _ := url.Parse("https://cdn.example/media.m3u8")
	for _, raw := range []string{
		"#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"key\"\nseg.ts\n",
		"#EXTM3U\n#EXT-X-PART:URI=\"part.ts\"\nseg.ts\n",
		"#EXTM3U\n#EXTINF:1,\nhttp://cdn.example/seg.ts\n",
		"#EXTM3U\n#EXTINF:1,\nhttps://unapproved.example/seg.ts\n",
		"#EXTM3U\n#EXTINF:1,\nhttps://127.0.0.1/seg.ts\n",
	} {
		lines, _, err := parseHLS([]byte(raw))
		if err == nil {
			_, err = rewriteHLS(lines, base, 0, func(u *url.URL, _ bool) (string, error) {
				if err := ValidatePlaybackTarget(u.String(), []string{"http://cdn.example", "https://cdn.example", "https://127.0.0.1"}, true); err != nil {
					return "", err
				}
				return "/safe", nil
			})
		}
		if err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	body := []byte("#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\",BYTERANGE=\"42@0\"\n#EXTINF:1,\n#EXT-X-BYTERANGE:100@42\nsegment.m4s\n")
	lines, _, err := parseHLS(body)
	if err != nil {
		t.Fatal(err)
	}
	out, err := rewriteHLS(lines, base, 0, func(u *url.URL, playlist bool) (string, error) {
		if playlist {
			return "", errors.New("expected a segment")
		}
		return "/safe" + u.Path, nil
	})
	if err != nil || !strings.Contains(string(out), "URI=\"/safe/init.mp4\",BYTERANGE=\"42@0\"") ||
		!strings.Contains(string(out), "#EXT-X-BYTERANGE:100@42\n/safe/segment.m4s") {
		t.Fatalf("%s %v", out, err)
	}
}
