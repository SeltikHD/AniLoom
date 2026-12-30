package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/SeltikHD/AniLoom/internal/provider/builtin"
	"github.com/SeltikHD/AniLoom/internal/tracking"
	"golang.org/x/term"
)

var accessTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]+$`)

func tokenPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "aniloom", "anilist-token"), nil
}

func writePrivateFile(path, token string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".anilist-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(token)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (a App) anilist(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: aniloom anilist auth-url|login|migrate|logout|list|favorites|sync")
	}
	if args[0] == "auth-url" && len(args) == 1 {
		id := os.Getenv("ANILOOM_ANILIST_CLIENT_ID")
		n, err := strconv.Atoi(id)
		if err != nil || n <= 0 {
			return errors.New("set ANILOOM_ANILIST_CLIENT_ID to your registered AniList application's numeric ID")
		}
		params := url.Values{"client_id": {id}, "response_type": {"token"}, "redirect_uri": {"https://anilist.co/api/v2/oauth/pin"}}
		_, err = fmt.Fprintln(a.out, "https://anilist.co/api/v2/oauth/authorize?"+params.Encode())
		return err
	}
	path, err := tokenPath()
	if err != nil {
		return err
	}
	vault := newAniListVault(path)
	switch args[0] {
	case "login":
		allowFile := len(args) == 2 && args[1] == "--allow-file"
		if len(args) != 1 && !allowFile {
			return errors.New("usage: aniloom anilist login [--allow-file]")
		}
		var data []byte
		if term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprint(a.diagnostic, "Paste AniList PIN access token: ")
			data, err = term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(a.diagnostic)
		} else {
			data, err = io.ReadAll(io.LimitReader(os.Stdin, 8194))
		}
		if err != nil {
			return err
		}
		token := strings.TrimSpace(string(data))
		if !validToken(token) {
			return errors.New("invalid AniList access token")
		}
		if _, err := builtin.NewAniListAccount(token).Viewer(ctx); err != nil {
			return err
		}
		file, err := vault.save(ctx, token, allowFile)
		if file && err == nil {
			fmt.Fprintln(a.diagnostic, "AniList token stored in the restricted configuration file.")
		}
		if errors.Is(err, errKeyringUnavailable) && !allowFile {
			return fmt.Errorf("%w; login --allow-file explicitly permits file storage", err)
		}
		return err
	case "migrate":
		if len(args) != 1 {
			return errors.New("usage: aniloom anilist migrate")
		}
		token, err := vault.fileToken()
		if err != nil {
			return err
		}
		_, err = vault.save(ctx, token, false)
		return err
	case "logout":
		if len(args) != 1 {
			return errors.New("usage: aniloom anilist logout")
		}
		return vault.logout(ctx)
	}
	token, file, err := vault.load(ctx)
	if err != nil {
		return err
	}
	if file {
		fmt.Fprintln(a.diagnostic, "Using the restricted AniList token file. Run aniloom anilist migrate to move it into an available keyring.")
	}
	account := builtin.NewAniListAccount(token)
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return errors.New("usage: aniloom anilist list")
		}
		rows, err := account.WatchingList(ctx)
		if err != nil {
			return err
		}
		return a.providerJSON(rows)
	case "favorites":
		page := 1
		if len(args) > 1 {
			page, err = strconv.Atoi(args[1])
			if len(args) != 2 || err != nil || page < 1 {
				return errors.New("usage: aniloom anilist favorites [PAGE]")
			}
		}
		ids, err := account.Favorites(ctx, page)
		if err != nil {
			return err
		}
		return a.providerJSON(ids)
	case "sync":
		return a.syncAniList(ctx, account, args[1:])
	default:
		return errors.New("unknown AniList account command")
	}
}

func (a App) syncAniList(ctx context.Context, account *builtin.AniList, args []string) error {
	flags := a.flags("anilist sync", "Usage: aniloom anilist sync [--status STATUS] [--expect UPDATED_AT] ID PROGRESS | --history ROW_ID")
	status := flags.String("status", "", "optional AniList status")
	expect := flags.Int64("expect", -1, "apply after checking the previewed updated_at revision; 0 for a new entry")
	history := flags.Int64("history", 0, "use a watched Local Library history row with an AniList link")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var id, progress int
	var localTimestamp int64
	if *history > 0 && flags.NArg() == 0 {
		rows, err := tracking.WatchingHistory(ctx, -1)
		if err != nil {
			return err
		}
		defer tracking.CloseGlobalTracker()
		for _, row := range rows {
			if row.ID != *history {
				continue
			}
			if row.Provider != "local" || row.State != "watched" {
				return errors.New("a watched Local Library entry is required")
			}
			local, _ := a.builtins.Find("local")
			title, err := local.Details(ctx, row.AnimeID)
			if err != nil {
				return err
			}
			id, progress, localTimestamp = title.AniListID, row.Episode, row.Updated
			break
		}
		if id == 0 {
			return errors.New("history row needs an explicit AniList association")
		}
	} else if *history == 0 && flags.NArg() == 2 {
		var err error
		id, err = strconv.Atoi(flags.Arg(0))
		if err != nil || id < 1 {
			return errors.New("invalid AniList title ID")
		}
		progress, err = strconv.Atoi(flags.Arg(1))
		if err != nil || progress < 0 {
			return errors.New("invalid AniList episode progress")
		}
	} else {
		return errors.New("supply an AniList ID and progress, or --history ROW_ID")
	}
	remote, err := account.Entry(ctx, id)
	if err != nil {
		return err
	}
	if *expect < 0 {
		return a.providerJSON(struct {
			Remote   builtin.ListEntry `json:"remote"`
			Progress int               `json:"proposed_progress"`
			Status   string            `json:"proposed_status,omitempty"`
		}{remote, progress, strings.ToUpper(*status)})
	}
	if localTimestamp > 0 && remote.UpdatedAt*1000 > localTimestamp {
		return errors.New("the remote entry is newer than local history")
	}
	if remote.UpdatedAt != *expect {
		return errors.New("remote entry changed; preview again")
	}
	return account.Sync(ctx, id, progress, strings.ToUpper(*status), *expect)
}
