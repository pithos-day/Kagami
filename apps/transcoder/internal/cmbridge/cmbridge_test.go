package cmbridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmlibrary"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// Timeshift は cmlibrary がセグメントを読む 2 つの interface を満たす
var (
	_ cmlibrary.LiveSegments = Timeshift{}
	_ cmlibrary.Timeshift    = Timeshift{}
)

const key = "live:1:720p:main"

// write は ffmpeg の代わりに、dir に start からの 2 秒のセグメントを count 本とプレイリストを書く
func write(t *testing.T, dir string, start time.Time, count int) {
	t.Helper()
	lines := []string{"#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-MEDIA-SEQUENCE:0"}
	for i := range count {
		name := fmt.Sprintf("seg%06d.ts", i)
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, 100), 0o644); err != nil {
			t.Fatal(err)
		}
		at := start.Add(time.Duration(i) * 2 * time.Second)
		lines = append(lines, "#EXT-X-PROGRAM-DATE-TIME:"+at.Format("2006-01-02T15:04:05.000-0700"), "#EXTINF:2.000000,", name)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.m3u8"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ingest は dir のセグメントを、アーカイブが want 本になるまで取り込む
func ingest(t *testing.T, st *timeshift.Store, dir string, want int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		st.Ingest(ctx, key, dir, time.Time{})
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(st.Window(key, time.Time{}, time.Now().Add(time.Hour))) < want {
		if time.Now().After(deadline) {
			t.Fatalf("取り込みが終わらない（%d 本のはず）", want)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
}

// TestTimeshift は、本物の timeshift.Store のセグメントが、同じ中身で cmlibrary の型になることを確かめる
func TestTimeshift(t *testing.T) {
	st, err := timeshift.New(filepath.Join(t.TempDir(), "ts"), 0, 3*time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	// 20 分前からの 3 本と、間を空けて 10 分前からの 2 本
	base := time.Now().Add(-20 * time.Minute).Truncate(time.Second)
	first, second := t.TempDir(), t.TempDir()
	write(t, first, base, 3)
	ingest(t, st, first, 3)
	write(t, second, base.Add(10*time.Minute), 2)
	ingest(t, st, second, 5)
	ts := Timeshift{Store: st}

	if got := ts.Keys(); len(got) != 1 || got[0] != key {
		t.Fatalf("Keys: %v", got)
	}
	// 途切れをまたぐ区間。名前・時刻・長さ・途切れの印が、Store のものと同じ
	from, to := base.Add(3*time.Second), base.Add(10*time.Minute+time.Second)
	want := st.Window(key, from, to)
	got := ts.Window(key, from, to)
	if len(want) != 3 || len(got) != len(want) {
		t.Fatalf("Window: %+v、Store は %+v", got, want)
	}
	for i, w := range want {
		g := got[i]
		if g.Name != w.Name || !g.Start.Equal(w.Start) || g.Duration != w.Duration || g.Discontinuity != w.Discontinuity || !g.End().Equal(w.End()) {
			t.Errorf("Window の %d 本目: %+v、Store は %+v", i, g, w)
		}
	}
	if !got[2].Discontinuity || got[1].Discontinuity {
		t.Errorf("途切れたあとの最初のセグメントにだけ印が付く: %+v", got)
	}
	if got := ts.Window("live:2:720p:main", from, to); got != nil {
		t.Errorf("ないアーカイブ: %+v", got)
	}
	if path, ok := ts.SegmentPath(key, got[0].Name); !ok || path == "" {
		t.Errorf("SegmentPath: %q %v", path, ok)
	}

	// 確保したセグメントは、中身が同じで、ファイルがある
	from, to = base.Add(time.Second), base.Add(3*time.Second)
	want = st.Window(key, from, to)
	held, err := ts.Hold(key, from, to, filepath.Join(t.TempDir(), "hold"))
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 2 || len(held) != len(want) {
		t.Fatalf("Hold: %+v、Store は %+v", held, want)
	}
	for i, w := range want {
		h := held[i]
		if h.Name != w.Name || !h.Start.Equal(w.Start) || h.Duration != w.Duration || h.Discontinuity != w.Discontinuity {
			t.Errorf("確保した %d 本目: %+v、Store は %+v", i, h, w)
		}
		if _, err := os.Stat(h.Path); err != nil || filepath.Base(h.Path) != h.Name {
			t.Errorf("確保した %d 本目のファイル: %s（%v）", i, h.Path, err)
		}
	}

	// セグメントが残っていない区間は、cmlibrary のエラーで返す（cmlibrary はこれで「残っていない」と見分ける）
	for name, k := range map[string]string{"見ていない区間": key, "ないアーカイブ": "live:2:720p:main"} {
		_, err := ts.Hold(k, base.Add(2*time.Minute), base.Add(3*time.Minute), filepath.Join(t.TempDir(), "none"))
		if !errors.Is(err, cmlibrary.ErrNotCovered) {
			t.Errorf("%s: %v、cmlibrary.ErrNotCovered のはず", name, err)
		}
	}
}

// TestFFmpeg は、録画ファイルの入力と長さを EPGStation から読むことを確かめる
func TestFFmpeg(t *testing.T) {
	epgstation := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/videos/9/duration" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"duration":1805.5}`))
	}))
	t.Cleanup(epgstation.Close)
	f := FFmpeg("ffmpeg", epgstation.URL)
	if got := f.VideoURL(9); f.Path != "ffmpeg" || got != epgstation.URL+"/api/videos/9" {
		t.Errorf("入力: %s %s", f.Path, got)
	}
	if got, err := f.Duration(context.Background(), 9); err != nil || got != 1805.5 {
		t.Errorf("長さ: %v %v", got, err)
	}
	if _, err := f.Duration(context.Background(), 10); err == nil {
		t.Error("ない録画ファイルの長さはエラー")
	}
}
