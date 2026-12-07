package encoding

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestNormalizeKeepsValidSettings(t *testing.T) {
	s := Defaults()
	s.Profile = "main"
	s.Live.Qualities[1].VideoBitrate = 4000
	got, fixed := Normalize(s)
	if len(fixed) != 0 || !reflect.DeepEqual(got, s) {
		t.Fatalf("正しい設定はそのまま: %+v %v", got, fixed)
	}
}

func TestNormalizeFixesFieldByField(t *testing.T) {
	s := Defaults()
	s.Deinterlace = "weird"
	s.Archive.CRF = 99
	// 画質は順番が違っても名前で合わせ、ないものと知らないものは既定にする
	s.Live.Qualities = []Quality{
		{Name: "480p", VideoBitrate: 900, AudioBitrate: 96},
		{Name: "1080p", VideoBitrate: 10, AudioBitrate: 192},
		{Name: "4k", VideoBitrate: 20000, AudioBitrate: 192},
	}
	got, fixed := Normalize(s)
	want := []string{"deinterlace", "live.qualities.1080p.videoBitrateKbps", "live.qualities.720p", "archive.crf"}
	if !reflect.DeepEqual(fixed, want) {
		t.Fatalf("直した項目: %v", fixed)
	}
	d := Defaults()
	if got.Deinterlace != d.Deinterlace || got.Archive.CRF != d.Archive.CRF {
		t.Fatalf("既定に戻す: %+v", got)
	}
	wantQ := []Quality{{Name: "1080p", VideoBitrate: 6000, AudioBitrate: 192}, d.Live.Qualities[1], {Name: "480p", VideoBitrate: 900, AudioBitrate: 96}}
	if !reflect.DeepEqual(got.Live.Qualities, wantQ) {
		t.Fatalf("画質: %+v", got.Live.Qualities)
	}
}

func TestNormalizeEmptyIsDefaults(t *testing.T) {
	got, _ := Normalize(Settings{})
	if !reflect.DeepEqual(got, Defaults()) {
		t.Fatalf("空なら既定: %+v", got)
	}
}

func TestFetch(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := Defaults()
	s.Live.Preset = "fast"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/encoding" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(s)
	}))
	defer srv.Close()
	got := Fetch(context.Background(), srv.URL, logger)
	if got.Error != "" || got.Settings.Live.Preset != "fast" {
		t.Fatalf("server から読む: %+v", got)
	}
	if got := Fetch(context.Background(), "", logger); got.Error == "" || !reflect.DeepEqual(got.Settings, Defaults()) {
		t.Fatalf("SERVER_URL がなければ既定: %+v", got)
	}
}
