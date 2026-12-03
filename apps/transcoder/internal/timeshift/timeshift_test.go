package timeshift

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ffmpeg の代わりに、セグメントとプレイリストを書く
type fakeFFmpeg struct {
	t     *testing.T
	dir   string
	start time.Time
	n     int
	lines []string
}

func (f *fakeFFmpeg) write(count int) {
	f.t.Helper()
	for range count {
		name := fmt.Sprintf("seg%06d.ts", f.n)
		if err := os.WriteFile(filepath.Join(f.dir, name), make([]byte, 100), 0o644); err != nil {
			f.t.Fatal(err)
		}
		at := f.start.Add(time.Duration(f.n*2) * time.Second)
		f.lines = append(f.lines,
			"#EXT-X-PROGRAM-DATE-TIME:"+at.Format("2006-01-02T15:04:05.000-0700"),
			"#EXTINF:2.000000,", name)
		f.n++
	}
	body := "#EXTM3U\n#EXT-X-VERSION:3\n" + strings.Join(f.lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(f.dir, "index.m3u8"), []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func newStore(t *testing.T, programStart time.Time) *Store {
	t.Helper()
	st, err := New(filepath.Join(t.TempDir(), "ts"), 0, func(context.Context, int64) (time.Time, bool) {
		return programStart, !programStart.IsZero()
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// ingest は ffmpeg が書いた分を取り込み終わるまで Ingest を動かす
func ingest(t *testing.T, st *Store, dir string, want int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		st.Ingest(ctx, "live:1:720p:main", 1, dir)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		a := st.find("live:1:720p:main")
		if a != nil {
			a.mu.Lock()
			n := len(a.segs)
			a.mu.Unlock()
			if n >= want {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("取り込みが終わらない（%d 件のはず）", want)
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestPlaylistKeepsWatchedRangesWithGaps(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.FixedZone("JST", 9*3600))
	st := newStore(t, time.Time{})
	st.now = func() time.Time { return base.Add(10 * time.Minute) }

	// 1 回目の視聴で 3 本、間を空けて 2 回目の視聴で 2 本
	first := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base}
	first.write(3)
	ingest(t, st, first.dir, 3)
	second := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base.Add(5 * time.Minute)}
	second.write(2)
	ingest(t, st, second.dir, 5)

	b, ok := st.Playlist("live:1:720p:main")
	if !ok {
		t.Fatal("プレイリストがない")
	}
	got := string(b)
	for _, want := range []string{
		"#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-DISCONTINUITY-SEQUENCE:0\n",
		"#EXT-X-PROGRAM-DATE-TIME:2026-12-03T23:00:00.000Z\n#EXTINF:2.000,\n0.ts\n#EXTINF:2.000,\n1.ts",
		"2.ts\n#EXT-X-DISCONTINUITY\n#EXT-X-PROGRAM-DATE-TIME:2026-12-03T23:05:00.000Z\n#EXTINF:2.000,\n3.ts",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q が含まれない:\n%s", want, got)
		}
	}
	if strings.Contains(got, "ENDLIST") {
		t.Fatal("ライブなので ENDLIST は付けない")
	}
	// ffmpeg の出力先からは移されている
	if _, err := os.Stat(filepath.Join(first.dir, "seg000000.ts")); !os.IsNotExist(err) {
		t.Fatal("セグメントはアーカイブに移す")
	}
	if p, ok := st.SegmentPath("live:1:720p:main", "4.ts"); !ok || filepath.Base(p) != "4.ts" {
		t.Fatalf("セグメントのファイル: %s %v", p, ok)
	}
	if _, ok := st.SegmentPath("live:1:720p:main", "5.ts"); ok {
		t.Fatal("まだないセグメント")
	}
}

func TestPruneKeepsCurrentProgram(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	// 番組は 8:00 開始。今は 9:00 なので、8:00 より前だけ消す
	st := newStore(t, base)
	st.now = func() time.Time { return base.Add(time.Hour) }

	f := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base.Add(-4 * time.Second)}
	f.write(4) // 7:59:56, 7:59:58, 8:00:00, 8:00:02
	ingest(t, st, f.dir, 4)
	st.Prune(context.Background())

	b, _ := st.Playlist("live:1:720p:main")
	got := string(b)
	if !strings.Contains(got, "#EXT-X-MEDIA-SEQUENCE:2\n") || strings.Contains(got, "\n1.ts") {
		t.Fatalf("番組の開始より前を消す:\n%s", got)
	}
	if _, ok := st.SegmentPath("live:1:720p:main", "1.ts"); ok {
		t.Fatal("消したセグメントは返さない")
	}

	// 番組が分からなくても直近 30 分は残す。それより古ければ全部消え、アーカイブも消える
	st.programStart = func(context.Context, int64) (time.Time, bool) { return time.Time{}, false }
	st.now = func() time.Time { return base.Add(31 * time.Minute) }
	st.Prune(context.Background())
	if _, ok := st.Playlist("live:1:720p:main"); ok {
		t.Fatal("古いものは消える")
	}
}

func TestPruneByTotalSize(t *testing.T) {
	base := time.Now()
	st := newStore(t, time.Time{})
	st.maxBytes = 250 // セグメントは 100 バイト
	f := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base}
	f.write(4)
	ingest(t, st, f.dir, 4)
	st.Prune(context.Background())
	b, _ := st.Playlist("live:1:720p:main")
	if !strings.Contains(string(b), "#EXT-X-MEDIA-SEQUENCE:2\n") {
		t.Fatalf("合計の上限に収まるまで古いものから消す:\n%s", b)
	}
}
