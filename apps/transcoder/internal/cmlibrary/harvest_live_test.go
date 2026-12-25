package cmlibrary

import (
	"context"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pithos-day/cm-detect/cmprint"
	"github.com/pithos-day/cm-detect/cmsignal"
)

// liveSegment は巻き戻し用のセグメントの長さ（秒）
const liveSegment = 2.0

// fakeTimeshift は録画（recording）を 2 秒ずつのセグメントにしたもの。key ごとに、
// 放送時刻 start から rec の長さだけ残っている。セグメントのファイル名は「録画の番号-セグメントの番号.ts」
type fakeTimeshift map[string]struct {
	videoFileID int64
	start       time.Time
	rec         recording
}

func (f fakeTimeshift) Keys() []string {
	var out []string
	for k := range f {
		out = append(out, k)
	}
	return out
}

func (f fakeTimeshift) Window(key string, from, to time.Time) []Segment {
	a, ok := f[key]
	if !ok {
		return nil
	}
	n := int(float64(len(a.rec.pcm)) / cmprint.SampleRate / liveSegment)
	var out []Segment
	for i := range n {
		s := Segment{Name: strconv.FormatInt(a.videoFileID, 10) + "-" + strconv.Itoa(i) + ".ts",
			Start: a.start.Add(time.Duration(float64(i) * liveSegment * float64(time.Second))), Duration: liveSegment}
		if s.End().After(from) && s.Start.Before(to) {
			out = append(out, s)
		}
	}
	return out
}

func (f fakeTimeshift) Hold(key string, from, to time.Time, dir string) ([]HeldSegment, error) {
	segs := f.Window(key, from, to)
	if len(segs) == 0 {
		return nil, ErrNotCovered
	}
	var out []HeldSegment
	for _, s := range segs {
		p := filepath.Join(dir, s.Name)
		// 中身はファイル名（流し込まれたものから、どこからかを分かるように）
		if err := os.WriteFile(p, []byte(s.Name+"\n"), 0o644); err != nil {
			return nil, err
		}
		out = append(out, HeldSegment{Segment: s, Path: p})
	}
	return out, nil
}

// fakeStream は、流し込まれたセグメントの区間ごとに、録画の手がかりを返す（時刻は区間の先頭から）
type fakeStream map[int64]recording

func (f fakeStream) AnalyzeStreams(_ context.Context, parts []func() (io.ReadCloser, error), _ int64, _ int) ([]cmsignal.Signals, error) {
	var out []cmsignal.Signals
	for _, open := range parts {
		ts, err := open()
		if err != nil {
			return nil, err
		}
		s := f.analyze(ts)
		if err := ts.Close(); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (f fakeStream) analyze(ts io.Reader) cmsignal.Signals {
	b, _ := io.ReadAll(ts)
	names := strings.Fields(string(b))
	id, from := segmentOf(names[0])
	_, last := segmentOf(names[len(names)-1])
	to := last + liveSegment
	r := f[id]
	out := cmsignal.Signals{Silences: [][2]float64{}}
	for _, s := range r.silences {
		if s[1] > from && s[0] < to {
			out.Silences = append(out.Silences, [2]float64{s[0] - from, s[1] - from})
		}
	}
	out.Logo = r.logo[int(from):min(len(r.logo), int(to))]
	return out
}

// segmentOf はセグメントのファイル名から、録画の番号と、録画の先頭からの秒数
func segmentOf(path string) (int64, float64) {
	name := strings.TrimSuffix(filepath.Base(path), ".ts")
	vf, i, _ := strings.Cut(name, "-")
	id, _ := strconv.ParseInt(vf, 10, 64)
	n, _ := strconv.Atoi(i)
	return id, float64(n) * liveSegment
}

type fakeSegmentMedia map[int64]recording

func (f fakeSegmentMedia) SegmentsAudio(_ context.Context, paths []string, from, seconds float64) ([]int16, error) {
	id, base := segmentOf(paths[0])
	pcm := f[id].pcm
	a := int((base + from) * cmprint.SampleRate)
	return pcm[a:min(len(pcm), a+int(seconds*cmprint.SampleRate))], nil
}

func (f fakeSegmentMedia) SegmentsClip(_ context.Context, _ []string, _, _ float64, dir string, threads int) error {
	for _, name := range []string{VideoFile, ThumbnailFile} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strconv.Itoa(threads)), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// TestHarvestLive は、ライブで見た番組の巻き戻し用のセグメントから、録画と同じく CM を集めることを確かめる。
// 同じ番組からは 2 度集めず、番組の時間の外の CM は集めない。録画から集めた同じ CM には流れた番組を足す
func TestHarvestLive(t *testing.T) {
	// 番組 1: 本編のあとに CM A・B・C、また本編。番組 2（違う局）: CM B・D・E
	recs := map[int64]recording{
		10: makeRecording(part{1, 300, false}, part{101, 15, true}, part{102, 15, true}, part{103, 15, true}, part{2, 255, false}),
		20: makeRecording(part{3, 200, false}, part{102, 15, true}, part{104, 15, true}, part{105, 15, true}, part{4, 455, false}),
	}
	start1 := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	start2 := start1.Add(2 * time.Hour)
	ts := fakeTimeshift{
		// 番組 1 は 1080p と 720p で見た（1080p は途中まで）
		"live:3269404144:1080p:main": {10, start1, recording{pcm: recs[10].pcm[:120*cmprint.SampleRate]}},
		"live:3269404144:720p:main":  {10, start1, recs[10]},
		"live:3269104120:720p:main":  {20, start2, recs[20]},
	}
	lib, err := Open(t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	h := NewHarvester(lib, fakeAnalyzer(recs), fakeMedia(recs))
	h.UseLive(ts, fakeStream(recs), fakeSegmentMedia(recs), t.TempDir())
	ctx := context.Background()

	cov := h.Coverage()
	if len(cov) != 2 {
		t.Fatalf("残っている区間: %+v", cov)
	}

	req := LiveRequest{ChannelID: 3269404144, ProgramID: 501, ProgramName: "番組イチ【字】",
		StartAt: start1.UnixMilli(), EndAt: start1.Add(10 * time.Minute).UnixMilli(), Threads: 2}
	got, err := h.HarvestLive(ctx, req)
	if err != nil || got.Units != 3 || got.New != 3 {
		t.Fatalf("番組 1: %+v %v", got, err)
	}
	if again, _ := h.HarvestLive(ctx, req); again != got {
		t.Errorf("2 度目: %+v", again)
	}
	entries := lib.Entries()
	var a *Entry
	for i, e := range entries {
		if e.Origin.Live && math.Abs(e.Origin.Start-300) < 0.5 {
			a = &entries[i]
		}
	}
	if a == nil || a.Origin.ProgramID != 501 || a.FirstAiredAt != start1.Add(300*time.Second).UnixMilli() || !a.HasVideo {
		t.Fatalf("ライブから集めた CM: %+v", entries)
	}

	// 番組 2 は CM B の途中から始まる番組とする。番組の前に流れた B は集めず、D・E を集める
	got, err = h.HarvestLive(ctx, LiveRequest{ChannelID: 3269104120, ProgramID: 502, ProgramName: "番組ニ",
		StartAt: start2.Add(210 * time.Second).UnixMilli(), EndAt: start2.Add(time.Hour).UnixMilli()})
	if err != nil || got.Units != 2 || got.New != 2 {
		t.Fatalf("番組 2: %+v %v", got, err)
	}
	// 5 分より短くしか見ていない番組は、局ロゴを見分けられないので集めない
	got, err = h.HarvestLive(ctx, LiveRequest{ChannelID: 3269104120, ProgramID: 503, ProgramName: "番組サン",
		StartAt: start2.Add(-time.Hour).UnixMilli(), EndAt: start2.Add(4 * time.Minute).UnixMilli()})
	if err != nil || got.Skipped == "" || got.Units != 0 {
		t.Errorf("短い番組: %+v %v", got, err)
	}

	// 見ていない番組は集めない
	got, err = h.HarvestLive(ctx, LiveRequest{ChannelID: 3269404144, ProgramID: 504, ProgramName: "番組サン",
		StartAt: start1.Add(time.Hour).UnixMilli(), EndAt: start1.Add(90 * time.Minute).UnixMilli()})
	if err != nil || got.Skipped == "" || got.Units != 0 {
		t.Errorf("見ていない番組: %+v %v", got, err)
	}
	if len(lib.HarvestedPrograms()) != 4 {
		t.Errorf("集め終えた番組: %+v", lib.HarvestedPrograms())
	}
}
