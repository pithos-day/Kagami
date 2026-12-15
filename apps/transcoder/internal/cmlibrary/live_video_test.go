package cmlibrary

import (
	"context"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmvprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// videoFrame は CM（seed）の k 番目のコマ（元の映像のコマごと）。seed が同じなら同じコマ
func videoFrame(seed uint64, k int) []byte {
	r := rand.New(rand.NewPCG(seed, uint64(k)))
	img := make([]byte, cmvprint.FrameBytes)
	var blocks [8][8]float64
	for y := range 8 {
		for x := range 8 {
			blocks[y][x] = 30 + r.Float64()*190
		}
	}
	for i := range img {
		img[i] = byte(blocks[i/cmvprint.Size/4][i%cmvprint.Size/4])
	}
	return img
}

// videoCM はライブの放送に流れる CM。from は放送の始まりからの秒
type videoCM struct {
	seed     uint64
	from     float64
	duration float64
}

// fakeVideo は集めた CM の映像（clip.mp4 のパスの CM の ID で決まる）と、ライブのセグメントのコマを作る
type fakeVideo struct {
	// clips は集めた CM の ID ごとの seed
	clips map[string]uint64
	// live はライブに流れる CM。セグメントのパスは「/seg/番号.ts」で、番号 i は放送の始まりから 2i 秒
	live []videoCM
}

const fakeClipFPS = 30000.0 / 1001

func (f fakeVideo) FileFrames(_ context.Context, path, fps string) ([]byte, error) {
	if fps != VideoPrintFPS {
		return nil, os.ErrInvalid
	}
	seed := f.clips[filepath.Base(filepath.Dir(path))]
	var out []byte
	// 前後に 1 秒の余白（余白は本編）を付けた 15 秒の CM
	for k := 0; float64(k) < 17*fakeClipFPS; k++ {
		t := float64(k) / fakeClipFPS
		if t < 1 || t >= 16 {
			out = append(out, videoFrame(999, k)...)
			continue
		}
		out = append(out, videoFrame(seed, int((t-1)*fakeClipFPS+0.5))...)
	}
	return out, nil
}

func (f fakeVideo) SegmentsFrames(_ context.Context, paths []string, fps string) ([]byte, error) {
	if len(paths) != 1 || fps != "10" {
		return nil, os.ErrInvalid
	}
	i, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(paths[0]), ".ts"))
	if err != nil {
		return nil, err
	}
	var out []byte
	for k := range 20 {
		out = append(out, f.liveFrame(float64(i)*liveSegment+float64(k)/10)...)
	}
	return out, nil
}

// liveFrame はライブの放送の始まりから t 秒のコマ
func (f fakeVideo) liveFrame(t float64) []byte {
	for _, c := range f.live {
		if t >= c.from && t < c.from+c.duration {
			return videoFrame(c.seed, int((t-c.from)*fakeClipFPS+0.5))
		}
	}
	return videoFrame(1000+uint64(math.Round(t*10)), 0) // 本編
}

// noAudio は音を読めない LiveAudio（照らし合わせた区間は、映像の指紋の分だけになる）
type noAudio struct{}

func (noAudio) SegmentsAudio(context.Context, []string, float64, float64) ([]int16, error) {
	return nil, os.ErrNotExist
}

// videoSegments は放送の始まりから seconds 秒までの、2 秒ずつのセグメント
type videoSegments struct {
	start   time.Time
	seconds float64
}

func (v videoSegments) Window(_ string, from, to time.Time) []timeshift.Segment {
	var out []timeshift.Segment
	for i := range int(v.seconds / liveSegment) {
		s := timeshift.Segment{Name: strconv.Itoa(i) + ".ts", Start: v.start.Add(time.Duration(float64(i) * liveSegment * float64(time.Second))), Duration: liveSegment}
		if s.End().After(from) && s.Start.Before(to) {
			out = append(out, s)
		}
	}
	return out
}

func (videoSegments) SegmentPath(_, name string) (string, bool) { return "/seg/" + name, true }

// TestLiveVideo は、集めた CM の映像の指紋で、ライブの CM を 1 コマから見つけることを確かめる。
// CM が続けて流れたとき、次の CM の最初の 1 コマしか受信していなくても、次の CM の区間を CM の長さの分まで返す
func TestLiveVideo(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	lib, clips := newVideoLibrary(t, ctx, 1, 2)
	video := fakeVideo{clips: clips, live: []videoCM{{1, 10.75, 15}, {2, 25.75, 15}}}
	// 作った指紋はファイルに残り、開き直しても読む
	again, err := Open(lib.dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if again.videoIndex().Len() != lib.videoIndex().Len() {
		t.Errorf("開き直した映像の指紋: %d コマ、%d コマのはず", again.videoIndex().Len(), lib.videoIndex().Len())
	}

	start := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	all := LiveFilter{UseUnjudged: true, MinPrograms: 1}
	// いま（受信しているところ）が seconds 秒のライブで、from 秒から聞く。映像の指紋は covered 秒から作るはず
	run := func(seconds, from, covered float64) LiveCM {
		end := start.Add(time.Duration(seconds * float64(time.Second)))
		d := NewLiveDetector(lib, videoSegments{start, seconds}, noAudio{}, slog.New(slog.DiscardHandler))
		d.UseVideo(video)
		d.now = func() time.Time { return end }
		go d.Run(ctx)
		go d.RunVideo(ctx)
		at := func(s float64) time.Time { return start.Add(time.Duration(s * float64(time.Second))) }
		return videoSettled(t, d, at(from), end, at(covered), all)
	}
	// 次の CM（25.75 秒から）は 25.9 秒の 1 コマしか受信していない（25.8 秒のコマは CM の端で、指紋にしていない）
	got := run(26, 0, 0)
	if !nearRanges(got.Ranges, start, [][2]float64{{10.75, 40.75}}) {
		t.Errorf("次の CM の 1 コマまで: %v", sinceStart(got.Ranges, start))
	}
	// 終わりまで受信すれば、CM のところだけ
	got = run(60, 0, 0)
	if !nearRanges(got.Ranges, start, [][2]float64{{10.75, 40.75}}) {
		t.Errorf("終わりまで: %v", sinceStart(got.Ranges, start))
	}
	if len(got.Covered) != 1 || got.Covered[0] != [2]int64{start.UnixMilli(), start.Add(60 * time.Second).UnixMilli()} {
		t.Errorf("照らし合わせた区間: %v", got.Covered)
	}
	// 本編の後ろ（CM のない区間）だけを頼めば、何も見つからない
	if got := run(60, 44, 42); len(got.Ranges) != 0 {
		t.Errorf("本編: %v", sinceStart(got.Ranges, start))
	}
	// いまから 1 分より前に終わったセグメントは、映像の指紋にしない（音の指紋に任せる）。
	// 指紋にした 38 秒からのセグメントで次の CM の終わりが見つかれば、その CM の始まりから返す
	got = run(100, 0, 38)
	if !nearRanges(got.Ranges, start, [][2]float64{{25.75, 40.75}}) || len(got.Covered) != 1 || got.Covered[0][0] != start.Add(38*time.Second).UnixMilli() {
		t.Errorf("古いセグメント: CM %v、照らし合わせた区間 %v", sinceStart(got.Ranges, start), sinceStart(got.Covered, start))
	}
}

// videoSettled は、Pending でなく、covered〜to を照らし合わせ終えるまで Get を繰り返す（音は読めないので、映像の指紋で）
func videoSettled(t *testing.T, d *LiveDetector, from, to, covered time.Time, f LiveFilter) LiveCM {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		got := d.Get("live:1:720p:main", from, to, f)
		if !got.Pending && len(got.Covered) == 1 && got.Covered[0] == [2]int64{covered.UnixMilli(), to.UnixMilli()} {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("映像の指紋にし終えません: %+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestLiveRangesVideo は、映像の指紋で見つけた CM は 1 コマでも使い、音の指紋の短い一致は使わないことを確かめる
func TestLiveRangesVideo(t *testing.T) {
	targets := map[string]float64{"a": 15}
	hit := liveHit{id: "a", start: 10_000, first: 10_000, last: 10_000, votes: 1, video: true}
	if got := liveRanges([]liveHit{hit}, targets, liveCovered{video: [][2]int64{{0, 10_100}}}, 0); len(got) != 1 || got[0] != [2]int64{10_000, 25_000} {
		t.Errorf("映像の 1 コマ: %v", got)
	}
	hit.video = false
	if got := liveRanges([]liveHit{hit}, targets, liveCovered{audio: [][2]int64{{0, 10_100}}}, 0); len(got) != 0 {
		t.Errorf("音の短い一致: %v", got)
	}
	// 音だけで見つけた CM は、音より先に進んだ映像の区間で区切らない（音はまだ一致が途切れた先を聞いていない）
	audio := liveHit{id: "a", start: 10_000, first: 10_100, last: 12_000, votes: 50}
	got := liveRanges([]liveHit{audio}, targets, liveCovered{audio: [][2]int64{{0, 13_000}}, video: [][2]int64{{0, 16_000}}}, 0)
	if len(got) != 1 || got[0] != [2]int64{10_000, 25_000} {
		t.Errorf("音だけの一致: %v", got)
	}
}

// newVideoLibrary は、seeds の 15 秒の CM（映像の指紋つき）を集めたライブラリ。clips は CM の ID ごとの seed
func newVideoLibrary(t *testing.T, ctx context.Context, seeds ...uint64) (*Library, map[string]uint64) {
	t.Helper()
	lib, err := Open(t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	clips := map[string]uint64{}
	lib.mu.Lock()
	for _, seed := range seeds {
		e := Entry{ID: newID(), Duration: 15, Padding: 1, HasVideo: true, Programs: []string{"番組"}}
		if err := os.MkdirAll(filepath.Join(lib.dir, e.ID), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := lib.saveEntryLocked(e); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(lib.dir, e.ID, printFile), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		clips[e.ID] = seed
		lib.addLocked(e, nil)
	}
	lib.mu.Unlock()
	go lib.RunVideoPrints(ctx, fakeVideo{clips: clips})
	deadline := time.Now().Add(10 * time.Second)
	for lib.videoIndex().Len() < len(seeds)*13*29 {
		if time.Now().After(deadline) {
			t.Fatalf("映像の指紋を作り終えません: %d コマ", lib.videoIndex().Len())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return lib, clips
}
