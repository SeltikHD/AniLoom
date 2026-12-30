package version

import (
	"fmt"
	"os"
	"strings"

	"github.com/SeltikHD/AniLoom/internal/tracking"
)

// Version is the default for source builds and can be set with -ldflags.
var Version = "0.1.0-alpha"

func init() {
	Version = strings.TrimPrefix(Version, "v")
}

// BuildTime and Commit are injected by the CI workflow via -ldflags.
var (
	BuildTime = "unknown"
	Commit    = "unknown"
)

func HasVersionArg() bool {
	if len(os.Args) > 1 {
		arg := os.Args[1]
		return arg == "--version" || arg == "-version" || arg == "-v" || arg == "--v" || arg == "version" || arg == " version"
	}
	return false
}

func ShowVersion() {
	fmt.Printf("AniLoom v%s", Version)
	if tracking.IsCgoEnabled {
		fmt.Println(" (with SQLite tracking)")
	} else {
		fmt.Println(" (without SQLite tracking)")
	}
}
