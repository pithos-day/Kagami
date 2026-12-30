package store

import (
	"errors"
	"testing"
)

func TestPreferences(t *testing.T) {
	s, path := open(t)
	u, err := s.Setup("pithos", "password1")
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"kagami.theme":               "dark",
		"kagami.captions":            "on",
		"kagami.hiddenChannels":      `[3273601024,400101]`,
		"kagami.commentAppearance":   `{"opacity":0.5,"scale":1.2,"heatmap":false}`,
		"kagami.screenshot.overlay":  `{"clock":false}`,
		"kagami.commentList.open":    "on",
		"kagami.commentList.columns": `{"no":true,"badge":false}`,
		"kagami.player.cmEffect":     `{"volume":20,"brightness":0}`,
		"kagami.shortcuts":           `{"playPause":["space","shift+p"],"clip":[],"dataBlue":["q"],"data10":["shift+0"]}`,
	} {
		if err := s.SetPreference(u.ID, key, value); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.Preferences(u.ID)
	if len(got) != 9 || got["kagami.theme"] != "dark" || got["kagami.screenshot.overlay"] != `{"clock":false}` {
		t.Fatalf("保存した設定: %v", got)
	}
	// 項目ごとに上書きする
	if err := reopened.SetPreference(u.ID, "kagami.theme", "light"); err != nil || reopened.Preferences(u.ID)["kagami.captions"] != "on" {
		t.Fatalf("ほかの項目は残す: %v %v", err, reopened.Preferences(u.ID))
	}
}

func TestPreferenceRejectsInvalid(t *testing.T) {
	s, _ := open(t)
	u, _ := s.Setup("pithos", "password1")
	for _, c := range [][2]string{
		{"kagami.volume", "0.5"},
		{"kagami.theme", "blue"},
		{"kagami.captions", "yes"},
		{"kagami.commentAppearance", `{"opacity":5}`},
		{"kagami.commentAppearance", `{"unknown":true}`},
		{"kagami.commentAppearance", `[1]`},
		{"kagami.commentAppearance", `{} {}`},
		{"kagami.screenshot.overlay", `{"clock":"on"}`},
		{"kagami.commentList.columns", `{"text":false}`},
		{"kagami.player.cmEffect", `{"volume":101}`},
		{"kagami.player.cmEffect", `{"brightness":-1}`},
		{"kagami.shortcuts", `{"unknown":["k"]}`},
		{"kagami.shortcuts", `{"mute":["m","n","o","p"]}`},
		{"kagami.shortcuts", `{"mute":[""]}`},
		{"kagami.shortcuts", `{"mute":"m"}`},
		{"kagami.shortcuts", `{"mute":null}`},
		{"kagami.hiddenChannels", `null`},
		{"kagami.hiddenChannels", `["400101"]`},
		{"kagami.hiddenChannels", `[0]`},
		{"kagami.hiddenChannels", `[1] [2]`},
	} {
		if err := s.SetPreference(u.ID, c[0], c[1]); !errors.Is(err, ErrInvalidPreference) {
			t.Fatalf("%s=%s は断る: %v", c[0], c[1], err)
		}
	}
	if err := s.SetPreference("nobody", "kagami.theme", "dark"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("いないユーザー: %v", err)
	}
}
