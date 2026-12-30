package commands

import (
	"reflect"
	"testing"
)

func TestPlaybackPreferencesPersist(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	p := playbackPreferences{Height: 1080, Audio: "ja", Subtitles: "pt-BR", Manual: true}
	if err := savePreferences(p); err != nil {
		t.Fatal(err)
	}
	got, err := loadPreferences()
	if err != nil || got != p {
		t.Fatalf("load: %+v %v", got, err)
	}
	if !reflect.DeepEqual(got.mpvArgs(), []string{"--alang=ja", "--slang=pt-BR"}) {
		t.Fatalf("MPV args: %v", got.mpvArgs())
	}
	p.Audio = "ja,--script=file"
	if err := savePreferences(p); err == nil {
		t.Fatal("invalid language accepted")
	}
}
