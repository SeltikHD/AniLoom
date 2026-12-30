package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAniListVaultMigrationAndLogout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "anilist-token")
	available := false
	stored := ""
	v := aniListVault{path: path, command: func(_ context.Context, input string, args ...string) (string, error) {
		if !available {
			return "", errKeyringUnavailable
		}
		switch args[0] {
		case "store":
			stored = input
		case "lookup":
			return stored, nil
		case "clear":
			stored = ""
		}
		return "", nil
	}}
	if _, err := v.save(t.Context(), "synthetic", false); !errors.Is(err, errKeyringUnavailable) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("implicit fallback: %v", err)
	}
	if file, err := v.save(t.Context(), "synthetic", true); err != nil || !file {
		t.Fatalf("explicit fallback: %v", err)
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("file permissions: %v %v", info, err)
	}
	token, err := v.fileToken()
	if err != nil || token != "synthetic" {
		t.Fatal("fixture token was not available")
	}
	available = true
	if file, err := v.save(t.Context(), token, false); err != nil || file {
		t.Fatalf("migration: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy file remains: %v", err)
	}
	if _, file, err := v.load(t.Context()); err != nil || file {
		t.Fatalf("vault lookup: %v", err)
	}
	available = false
	if _, _, err := v.load(t.Context()); !errors.Is(err, errKeyringUnavailable) {
		t.Fatalf("locked keyring should fail: %v", err)
	}
	available = true
	if err := v.logout(t.Context()); err != nil || stored != "" {
		t.Fatalf("logout: %v", err)
	}
}
