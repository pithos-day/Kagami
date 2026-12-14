package timeshift

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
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
	// window はプレイリストに残す本数（-hls_list_size）。0 なら全部
	window int
	// seconds はセグメントの長さ。0 なら 2 秒
	seconds float64
	at      time.Time
}

func (f *fakeFFmpeg) write(count int) {
	f.t.Helper()
	seconds := f.seconds
	if seconds == 0 {
		seconds = 2
	}
	if f.at.IsZero() {
		f.at = f.start
	}
	for range count {
		name := fmt.Sprintf("seg%06d.ts", f.n)
		if err := os.WriteFile(filepath.Join(f.dir, name), make([]byte, 100), 0o644); err != nil {
			f.t.Fatal(err)
		}
		f.lines = append(f.lines,
			"#EXT-X-PROGRAM-DATE-TIME:"+f.at.Format("2006-01-02T15:04:05.000-0700"),
			fmt.Sprintf("#EXTINF:%f,", seconds), name)
		f.at = f.at.Add(time.Duration(seconds * float64(time.Second)))
		f.n++
	}
	lines, first := f.lines, 0
	if f.window > 0 && f.n > f.window {
		first = f.n - f.window
		lines = lines[first*3:]
	}
	body := fmt.Sprintf("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-MEDIA-SEQUENCE:%d\n", first) + strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(f.dir, "index.m3u8"), []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func newStore(t *testing.T) *Store {
	t.Helper()
	st, err := New(filepath.Join(t.TempDir(), "ts"), 0, 3*time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// ingest は ffmpeg が書いた分を取り込み終わるまで Ingest を動かす
func ingest(t *testing.T, st *Store, dir string, want int) {
	ingestFrom(t, st, dir, want, time.Time{})
}

// ingestFrom は base からの長さで時刻を付けて取り込む
func ingestFrom(t *testing.T, st *Store, dir string, want int, base time.Time) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		st.Ingest(ctx, "live:1:720p:main", dir, base)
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
	st := newStore(t)
	st.now = func() time.Time { return base.Add(10 * time.Minute) }

	// 1 回目の視聴で 3 本、間を空けて 2 回目の視聴で 2 本
	first := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base}
	first.write(3)
	ingest(t, st, first.dir, 3)
	second := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base.Add(5 * time.Minute)}
	second.write(2)
	ingest(t, st, second.dir, 5)

	b, ok := st.Playlist("live:1:720p:main", false)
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
	// 放送時刻からセグメントとその中の位置を引く。見ていない時刻はない
	if p, offset, ok := st.SegmentAt("live:1:720p:main", base.Add(5*time.Minute+3500*time.Millisecond)); !ok || filepath.Base(p) != "4.ts" || offset != 1.5 {
		t.Fatalf("放送時刻のセグメント: %s %v %v", p, offset, ok)
	}
	if _, _, ok := st.SegmentAt("live:1:720p:main", base.Add(time.Minute)); ok {
		t.Fatal("見ていない時刻")
	}
}

func TestPruneKeepsRecentHours(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	// 今は 11:00 なので、3 時間前の 8:00 より前だけ消す
	st := newStore(t)
	st.now = func() time.Time { return base.Add(3 * time.Hour) }

	f := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base.Add(-4 * time.Second)}
	f.write(4) // 7:59:56, 7:59:58, 8:00:00, 8:00:02
	ingest(t, st, f.dir, 4)
	st.Prune()

	b, _ := st.Playlist("live:1:720p:main", false)
	got := string(b)
	if !strings.Contains(got, "#EXT-X-MEDIA-SEQUENCE:2\n") || strings.Contains(got, "\n1.ts") {
		t.Fatalf("3 時間より前を消す:\n%s", got)
	}
	if _, ok := st.SegmentPath("live:1:720p:main", "1.ts"); ok {
		t.Fatal("消したセグメントは返さない")
	}

	// 全部古くなれば、アーカイブも消える
	st.now = func() time.Time { return base.Add(4 * time.Hour) }
	st.Prune()
	if _, ok := st.Playlist("live:1:720p:main", false); ok {
		t.Fatal("古いものは消える")
	}
}

func TestPruneByTotalSize(t *testing.T) {
	base := time.Now()
	st := newStore(t)
	st.maxBytes = 250 // セグメントは 100 バイト
	f := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base}
	f.write(4)
	ingest(t, st, f.dir, 4)
	st.Prune()
	b, _ := st.Playlist("live:1:720p:main", false)
	if !strings.Contains(string(b), "#EXT-X-MEDIA-SEQUENCE:2\n") {
		t.Fatalf("合計の上限に収まるまで古いものから消す:\n%s", b)
	}
}

func TestPlaylistDeltaSkipsOldSegments(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	st := newStore(t)
	st.now = func() time.Time { return base.Add(5 * time.Minute) }
	// 2 秒のセグメントを 60 本（2 分）。8:01:00 より前に終わる 29 本を省く
	f := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base}
	f.write(60)
	ingest(t, st, f.dir, 60)

	full, _ := st.Playlist("live:1:720p:main", false)
	if !strings.Contains(string(full), "#EXT-X-SERVER-CONTROL:CAN-SKIP-UNTIL=60.0\n") || strings.Contains(string(full), "EXT-X-SKIP:") {
		t.Fatalf("全体のプレイリストは省けることを知らせるだけ:\n%s", full)
	}
	b, _ := st.Playlist("live:1:720p:main", true)
	got := string(b)
	for _, want := range []string{
		"#EXT-X-VERSION:9\n",
		"#EXT-X-MEDIA-SEQUENCE:0\n",
		"#EXT-X-SKIP:SKIPPED-SEGMENTS=29\n#EXT-X-PROGRAM-DATE-TIME:2026-12-04T08:00:58.000Z\n#EXTINF:2.000,\n29.ts\n",
		"\n59.ts\n",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q が含まれない:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\n28.ts\n") {
		t.Fatalf("省いたセグメントは書かない:\n%s", got)
	}
}

func TestIngestKeepsBroadcastOrder(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	st := newStore(t)
	st.now = func() time.Time { return base.Add(10 * time.Minute) }

	// 録画から 8:00:00 の分を 3 本（ffmpeg は書いた時刻を付けるが、base からの長さで付け直す）
	rec := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base.Add(time.Hour)}
	rec.write(3)
	ingestFrom(t, st, rec.dir, 3, base)
	if end, ok := st.LastEnd("live:1:720p:main"); !ok || !end.Equal(base.Add(6*time.Second)) {
		t.Fatalf("base からの長さで時刻を付ける: %v", end)
	}

	// ライブに切り替えたら 8:00:02 から書いてきた。重なる 2 本を捨て、はみ出す 1 本は前の続きにする
	live := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base.Add(2 * time.Second)}
	live.write(4) // 8:00:02, 8:00:04, 8:00:06, 8:00:08
	ingest(t, st, live.dir, 5)
	a := st.find("live:1:720p:main")
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.segs) != 5 {
		t.Fatalf("重なる分は捨てる: %d 本", len(a.segs))
	}
	for i := 1; i < len(a.segs); i++ {
		if a.segs[i].start.Before(a.segs[i-1].end()) {
			t.Fatalf("時刻の順に並ぶ: %v の後に %v", a.segs[i-1].start, a.segs[i].start)
		}
	}
}

// ライブの変換はプレイリストに直近の数本しか残さない。番号で数えて、外れた分は切れ目にする
func TestIngestSlidingPlaylist(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	st := newStore(t)
	st.now = func() time.Time { return base.Add(time.Minute) }
	f := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base, window: 2}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		st.Ingest(ctx, "live:1:720p:main", f.dir, time.Time{})
		close(done)
	}()
	count := func() int {
		a := st.find("live:1:720p:main")
		if a == nil {
			return 0
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.segs)
	}
	waitFor := func(want int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for count() < want {
			if time.Now().After(deadline) {
				t.Fatalf("取り込みが終わらない（%d 件のはず、%d 件）", want, count())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	f.write(3) // 窓は 1, 2 番。0 番は取り込む前に外れた
	waitFor(2)
	f.write(1) // 窓は 2, 3 番。2 番はもう取り込んだ
	waitFor(3)
	cancel()
	<-done

	a := st.find("live:1:720p:main")
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.segs) != 3 {
		t.Fatalf("取り込んだ分を二重に入れない: %d 本", len(a.segs))
	}
	if !a.segs[0].start.Equal(base.Add(2 * time.Second)) {
		t.Errorf("窓の先頭から取り込む: %v", a.segs[0].start)
	}
	if a.segs[1].discontinuity || a.segs[2].discontinuity {
		t.Errorf("続けて取り込んだ分に切れ目は入れない")
	}
}

// 0.5 秒のセグメントが前とつながっているときは、重なりとみなして捨てない
func TestIngestKeepsShortSegments(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	st := newStore(t)
	st.now = func() time.Time { return base.Add(time.Minute) }
	f := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base, seconds: 0.5005}
	f.write(4)
	ingest(t, st, f.dir, 4)
}

func TestThumbnailIndex(t *testing.T) {
	for _, c := range []struct {
		start, end float64
		want       int64
	}{
		{0, 0.5, 0},   // 先頭
		{0.5, 1, 0},   // 短くて中に画像がない → 直前
		{1, 1.5, 1},   // ちょうど始まる画像
		{1.5, 3.5, 2}, // 中の最初の画像
		{4.002, 6.004, 5},
	} {
		if got := thumbnailIndex(c.start, c.end); got != c.want {
			t.Errorf("thumbnailIndex(%v, %v) = %d, want %d", c.start, c.end, got, c.want)
		}
	}
}

func TestIngestAttachesThumbnails(t *testing.T) {
	st := newStore(t)
	f := &fakeFFmpeg{t: t, dir: t.TempDir(), start: time.Now().Add(-time.Minute), seconds: 0.5}
	// 変換は 1 秒ごとに縮小画像を書く
	for n := range 7 {
		if err := os.WriteFile(filepath.Join(f.dir, thumbnailName(int64(n))), []byte(fmt.Sprintf("t%d", n)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 0.5 秒が 4 本（0〜2 秒）と、2 秒が 2 本（2〜6 秒）
	f.write(4)
	f.seconds = 2
	f.write(2)
	ingest(t, st, f.dir, 6)

	a := st.find("live:1:720p:main")
	for seq, want := range []string{"t0", "t0", "t1", "t1", "t2", "t4"} {
		b, err := os.ReadFile(filepath.Join(a.dir, thumbnailFile(int64(seq))))
		if err != nil || string(b) != want {
			t.Errorf("%d 本目の画像: %q %v, want %q", seq, b, err, want)
		}
	}
	// 使い終わった画像は変換の出力先から消す（6 秒の画像は次のセグメントで使う）
	for n, want := range map[int64]bool{0: false, 3: false, 5: false, 6: true} {
		_, err := os.Stat(filepath.Join(f.dir, thumbnailName(n)))
		if (err == nil) != want {
			t.Errorf("thumb%d が残っているか: %v, want %v", n, err == nil, want)
		}
	}

	path, _, ok := st.SegmentAt("live:1:720p:main", f.start.Add(5*time.Second))
	if !ok {
		t.Fatal("5 秒のセグメントがない")
	}
	if thumb, ok := ThumbnailOf(path); !ok || filepath.Base(thumb) != "5.jpg" {
		t.Fatalf("5 秒の画像: %q %v", thumb, ok)
	}
	// セグメントを消したら画像も消す
	a.DropOldest()
	if _, err := os.Stat(filepath.Join(a.dir, thumbnailFile(0))); !os.IsNotExist(err) {
		t.Fatal("消したセグメントの画像が残っている")
	}
}

// TestIngestAligned は、セグメントの時刻を align で直して取り込むことを確かめる
func TestIngestAligned(t *testing.T) {
	base := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	st := newStore(t)
	st.now = func() time.Time { return base.Add(time.Minute) }
	f := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base}
	f.write(2)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var paths []string
	go func() {
		st.IngestAligned(ctx, "live:1:720p:main", f.dir, func(path string, pdt time.Time) time.Time {
			paths = append(paths, filepath.Base(path))
			return pdt.Add(-360 * time.Millisecond)
		})
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		a := st.find("live:1:720p:main")
		if a != nil {
			a.mu.Lock()
			n := len(a.segs)
			a.mu.Unlock()
			if n == 2 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("取り込みが終わらない")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done

	a := st.find("live:1:720p:main")
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, s := range a.segs {
		if want := base.Add(time.Duration(i)*2*time.Second - 360*time.Millisecond); !s.start.Equal(want) {
			t.Errorf("%d 本目の時刻: %v、%v のはず", i, s.start, want)
		}
	}
	if want := []string{"seg000000.ts", "seg000001.ts"}; !slices.Equal(paths, want) {
		t.Errorf("align に渡したファイル: %v", paths)
	}
}
