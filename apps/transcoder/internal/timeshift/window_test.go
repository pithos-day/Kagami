package timeshift

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowAndHold(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.FixedZone("JST", 9*3600))
	st := newStore(t)
	st.now = func() time.Time { return base.Add(10 * time.Minute) }
	const key = "live:1:720p:main"

	// 0〜6 秒の 3 本と、間を空けて 5 分からの 2 本
	first := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base}
	first.write(3)
	ingest(t, st, first.dir, 3)
	second := &fakeFFmpeg{t: t, dir: t.TempDir(), start: base.Add(5 * time.Minute)}
	second.write(2)
	ingest(t, st, second.dir, 5)

	// 区間にかかるセグメントだけ。端にかかるものも入れる
	got := st.Window(key, base.Add(3*time.Second), base.Add(5*time.Second))
	if len(got) != 2 || got[0].Name != "1.ts" || got[1].Name != "2.ts" || got[0].Discontinuity || got[1].Discontinuity {
		t.Fatalf("区間のセグメント: %+v", got)
	}
	// 途切れをまたぐと、途切れたあとの最初のセグメントに印を付ける
	got = st.Window(key, base.Add(5*time.Second), base.Add(5*time.Minute+time.Second))
	if len(got) != 2 || got[0].Name != "2.ts" || got[0].Discontinuity || got[1].Name != "3.ts" || !got[1].Discontinuity {
		t.Fatalf("途切れをまたぐ区間: %+v", got)
	}
	if got := st.Window(key, base.Add(time.Minute), base.Add(2*time.Minute)); len(got) != 0 {
		t.Fatalf("見ていない区間: %+v", got)
	}
	if got := st.Window("live:2:720p:main", base, base.Add(time.Minute)); got != nil {
		t.Fatalf("ないアーカイブ: %+v", got)
	}

	playlist := string(WindowPlaylist(st.Window(key, base, base.Add(5*time.Minute+4*time.Second)), func(name string) string {
		return name + "?q=1"
	}))
	for _, want := range []string{
		"#EXT-X-PLAYLIST-TYPE:VOD\n",
		"#EXT-X-PROGRAM-DATE-TIME:2026-12-03T23:00:02.000Z\n#EXTINF:2.000,\n1.ts?q=1\n",
		"#EXT-X-DISCONTINUITY\n#EXT-X-PROGRAM-DATE-TIME:2026-12-03T23:05:00.000Z\n#EXTINF:2.000,\n3.ts?q=1\n",
		"#EXT-X-ENDLIST\n",
	} {
		if !strings.Contains(playlist, want) {
			t.Fatalf("%q が含まれない:\n%s", want, playlist)
		}
	}

	dir := filepath.Join(st.root, "hold-test")
	held, err := st.Hold(key, base.Add(time.Second), base.Add(3*time.Second), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(held) != 2 || filepath.Base(held[0].Path) != "0.ts" || filepath.Base(held[1].Path) != "1.ts" {
		t.Fatalf("確保したセグメント: %+v", held)
	}
	// アーカイブから消しても、確保したものは残る
	st.Prune()
	a := st.find(key)
	a.mu.Lock()
	a.dropFirstLocked()
	a.mu.Unlock()
	if _, err := os.Stat(held[0].Path); err != nil {
		t.Fatalf("確保したセグメントが消えた: %v", err)
	}
	if _, err := st.Hold(key, base.Add(time.Minute), base.Add(2*time.Minute), filepath.Join(st.root, "none")); err != ErrNotCovered {
		t.Fatalf("見ていない区間は ErrNotCovered: %v", err)
	}
}
