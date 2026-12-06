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
}

func TestPruneKeepsRecentHours(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	// 今は 11:00 なので、3 時間前の 8:00 より前だけ消す
	st := newStore(t)
	st.now = func() time.Time { return base.Add(3 * time.Hour) }

	f := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base.Add(-4 * time.Second)}
	f.write(4) // 7:59:56, 7:59:58, 8:00:00, 8:00:02
	ingest(t, st, f.dir, 4)
	st.Prune(context.Background())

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
	st.Prune(context.Background())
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
	st.Prune(context.Background())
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

func TestRunBeforeFindsContiguousRangeEndingAtRecordingStart(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.FixedZone("JST", 9*3600))
	st := newStore(t)
	st.now = func() time.Time { return base.Add(10 * time.Minute) }

	// 8:00:00 から 3 本見て、間を空けて 8:05:00 から 5 本（8:05:00〜8:05:10）見た
	first := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base}
	first.write(3)
	ingest(t, st, first.dir, 3)
	second := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base.Add(5 * time.Minute)}
	second.write(5)
	ingest(t, st, second.dir, 8)
	keys := []string{"live:1:1080p:main", "live:1:720p:main"}

	// 番組が 8:05:02 に始まり、録画が 8:05:09 から: 番組の開始より前のセグメントは含めない
	r, ok := st.RunBefore(keys, base.Add(5*time.Minute+2*time.Second), base.Add(5*time.Minute+9*time.Second), 5*time.Second)
	if !ok || !r.Start.Equal(base.Add(5*time.Minute+2*time.Second)) || !r.End.Equal(base.Add(5*time.Minute+10*time.Second)) {
		t.Fatalf("8:05:02〜8:05:10 のはず: %v %v〜%v", ok, r.Start, r.End)
	}
	var b strings.Builder
	if n, err := r.WriteTo(&b); err != nil || n != 4*100 {
		t.Fatalf("4 本をつなげて書く: %d %v", n, err)
	}

	// 番組の開始が前の視聴より前でも、切れ目より前はつながっていないので含めない
	r, ok = st.RunBefore(keys, base, base.Add(5*time.Minute+10*time.Second), 5*time.Second)
	if !ok || !r.Start.Equal(base.Add(5*time.Minute)) {
		t.Fatalf("切れ目のあとから: %v %v", ok, r.Start)
	}

	// 録画の開始の直前まで見ていなければ使わない
	if _, ok := st.RunBefore(keys, base, base.Add(6*time.Minute), 5*time.Second); ok {
		t.Fatal("録画の開始と離れた区間は使わない")
	}
}
