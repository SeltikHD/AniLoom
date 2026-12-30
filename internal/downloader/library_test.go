package downloader

import (
	"path/filepath"
	"testing"

	"github.com/SeltikHD/AniLoom/internal/downloads"
	"github.com/SeltikHD/AniLoom/internal/util"
	"github.com/stretchr/testify/assert"
)

func TestLibraryFallbackDestination(t *testing.T) {
	lib, output, request := util.DownloadLibrary, util.GlobalOutputDir, util.GlobalDownloadRequest
	t.Cleanup(func() { util.DownloadLibrary, util.GlobalOutputDir, util.GlobalDownloadRequest = lib, output, request })
	util.DownloadLibrary = &downloads.Library{Saved: t.TempDir()}
	util.GlobalDownloadRequest = nil
	for _, override := range []string{"", t.TempDir()} {
		util.GlobalOutputDir = override
		d := NewEpisodeDownloader(nil, "https://example.test/video/foo")
		want := util.DownloadLibrary.Saved
		if override != "" {
			want = override
		}
		assert.Equal(t, filepath.Join(want, "foo"), d.config.OutputDir)
	}
}
