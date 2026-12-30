package commands

import (
	"testing"

	"github.com/SeltikHD/AniLoom/internal/provider/stremio"
)

func TestPreferredStreamHonorsResolutionAndApproval(t *testing.T) {
	rows := []stremio.Stream{{Height: 720, Unavailable: "origin"}, {Height: 1080}, {Height: 480}, {Height: 720}, {}}
	for _, fixture := range []struct{ height, want int }{{0, 1}, {1080, 1}, {720, 3}, {800, 3}, {400, 2}} {
		if got := preferredStream(rows, fixture.height); got != fixture.want {
			t.Errorf("height %d: selected %d, want %d", fixture.height, got, fixture.want)
		}
	}
}
