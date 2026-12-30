package commands

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

var errKeyringUnavailable = errors.New("AniList keyring unavailable; on Linux install secret-tool and unlock Secret Service")

type aniListVault struct {
	path    string
	command func(context.Context, string, ...string) (string, error)
}

func newAniListVault(path string) aniListVault {
	return aniListVault{path: path, command: secretTool}
}

func secretTool(ctx context.Context, input string, args ...string) (string, error) {
	if runtime.GOOS != "linux" {
		return "", errKeyringUnavailable
	}
	binary, err := exec.LookPath("secret-tool")
	if err != nil {
		return "", errKeyringUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdin = strings.NewReader(input)
	data, err := cmd.Output()
	if err != nil {
		return "", errKeyringUnavailable
	}
	return strings.TrimSpace(string(data)), nil
}

func (v aniListVault) marked() (bool, error) {
	info, err := os.Lstat(v.path + ".keyring")
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("invalid AniList credential marker")
	}
	return true, nil
}

func validToken(token string) bool {
	return len(token) <= 8192 && accessTokenPattern.MatchString(token)
}

func (v aniListVault) fileToken() (string, error) {
	info, err := os.Lstat(v.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8192 {
		return "", errors.New("AniList login is required")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return "", errors.New("AniList token file must be private (chmod 600)")
	}
	f, err := os.Open(v.path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil {
		return "", err
	}
	token := string(data)
	if !validToken(token) {
		return "", errors.New("invalid saved AniList access token")
	}
	return token, nil
}

func (v aniListVault) load(ctx context.Context) (token string, file bool, err error) {
	keyring, err := v.marked()
	if err != nil {
		return "", false, err
	}
	if !keyring {
		token, err = v.fileToken()
		return token, true, err
	}
	token, err = v.command(ctx, "", "lookup", "application", "aniloom", "credential", "anilist")
	if err != nil {
		return "", false, err
	}
	if !validToken(token) {
		return "", false, errors.New("AniList login is required")
	}
	return token, false, nil
}

func (v aniListVault) save(ctx context.Context, token string, allowFile bool) (file bool, err error) {
	if !validToken(token) {
		return false, errors.New("invalid AniList access token")
	}
	marked, err := v.marked()
	if err != nil {
		return false, err
	}
	// Create the marker before writing to Secret Service. If the write fails,
	// retain an existing marker or roll back a newly created one.
	if !marked {
		if err := writePrivateFile(v.path+".keyring", "secret-service\n"); err != nil {
			return false, err
		}
	}
	_, err = v.command(ctx, token, "store", "--label=AniLoom AniList", "application", "aniloom", "credential", "anilist")
	if err != nil {
		if marked {
			return false, err
		}
		if removeErr := os.Remove(v.path + ".keyring"); removeErr != nil {
			return false, removeErr
		}
		if allowFile {
			return true, writePrivateFile(v.path, token)
		}
		return false, err
	}
	if err := removeCredentialFile(v.path); err != nil {
		return false, errors.New("saved to the keyring, but the old token file could not be removed")
	}
	return false, nil
}

func (v aniListVault) logout(ctx context.Context) error {
	marked, err := v.marked()
	if err != nil {
		return err
	}
	if marked {
		if _, err := v.command(ctx, "", "clear", "application", "aniloom", "credential", "anilist"); err != nil {
			return err
		}
	}
	if err := removeCredentialFile(v.path); err != nil {
		return err
	}
	return removeCredentialFile(v.path + ".keyring")
}

func removeCredentialFile(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
