package cmlibrary

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmsignal"
)

// sound は seed から決まる、音の高さが 0.1 秒ごとに変わる和音（CM や本編の代わり）
func sound(seed uint64, seconds float64) []float64 {
	r := rand.New(rand.NewPCG(seed, seed))
	n := int(seconds * cmprint.SampleRate)
	out := make([]float64, n)
	step := cmprint.SampleRate / 10
	for s := 0; s < n; s += step {
		var freqs []float64
		for range 3 {
			freqs = append(freqs, 300+r.Float64()*3200)
		}
		for i := s; i < min(n, s+step); i++ {
			t := float64(i) / cmprint.SampleRate
			for _, f := range freqs {
				out[i] += 0.1 * math.Sin(2*math.Pi*f*t)
			}
		}
	}
	return out
}

// part は録画の一部（seconds 秒の seed の音。cm なら局ロゴが消える）
type part struct {
	seed    uint64
	seconds float64
	cm      bool
}

// recording は parts を並べた録画。CM と CM の切れ目（CM の前後も）に 0.8 秒の無音を入れる
type recording struct {
	pcm      []int16
	silences [][2]float64
	logo     []float32
}

func makeRecording(parts ...part) recording {
	var x []float64
	var rec recording
	for i, p := range parts {
		start := float64(len(x)) / cmprint.SampleRate
		if p.cm || i > 0 && parts[i-1].cm {
			rec.silences = append(rec.silences, [2]float64{start - 0.4, start + 0.4})
		}
		x = append(x, sound(p.seed, p.seconds)...)
		for range int(p.seconds) {
			if p.cm {
				rec.logo = append(rec.logo, 0.05)
			} else {
				rec.logo = append(rec.logo, 0.8)
			}
		}
	}
	for _, s := range rec.silences {
		for i := int(s[0] * cmprint.SampleRate); i < int(s[1]*cmprint.SampleRate) && i < len(x); i++ {
			x[i] = 0
		}
	}
	rec.pcm = make([]int16, len(x))
	for i, v := range x {
		rec.pcm[i] = int16(v * 32767)
	}
	return rec
}

type fakeAnalyzer map[int64]recording

func (f fakeAnalyzer) Wait(_ context.Context, videoFileID, _ int64, _ string, _ int) (cmsignal.Signals, error) {
	r, ok := f[videoFileID]
	if !ok {
		return cmsignal.Signals{}, cmsignal.ErrRecording
	}
	return cmsignal.Signals{Silences: r.silences, Logo: r.logo}, nil
}

type fakeMedia map[int64]recording

func (f fakeMedia) Duration(_ context.Context, id int64) (float64, error) {
	return float64(len(f[id].pcm)) / cmprint.SampleRate, nil
}

func (f fakeMedia) Audio(_ context.Context, id int64, from, seconds float64) ([]int16, error) {
	pcm := f[id].pcm
	a := int(from * cmprint.SampleRate)
	return pcm[a:min(len(pcm), a+int(seconds*cmprint.SampleRate))], nil
}

// Clip は、スレッドの上限を映像のファイルの中身にして残す（依頼の上限が届くかを確かめる）
func (f fakeMedia) Clip(_ context.Context, _ int64, _, _ float64, dir string, threads int) error {
	for _, name := range []string{VideoFile, ThumbnailFile} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strconv.Itoa(threads)), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func TestHarvest(t *testing.T) {
	dir := t.TempDir()
	logger := slog.New(slog.DiscardHandler)
	// 録画 1: 本編のあとに CM A・B・C、また本編
	// 録画 2（違う番組）: CM B・D・E。B は録画 1 と同じ CM
	recs := map[int64]recording{
		10: makeRecording(part{1, 300, false}, part{101, 15, true}, part{102, 15, true}, part{103, 15, true}, part{2, 255, false}),
		20: makeRecording(part{3, 200, false}, part{102, 15, true}, part{104, 15, true}, part{105, 15, true}, part{4, 155, false}),
	}
	lib, err := Open(dir, logger)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHarvester(lib, fakeAnalyzer(recs), fakeMedia(recs))
	ctx := context.Background()
	got, err := h.Harvest(ctx, Request{RecordedID: 1, VideoFileID: 10, ChannelID: 3269404144, ProgramName: "番組イチ【字】", StartAt: 1_000_000, Threads: 2})
	if err != nil || got.Units != 3 || got.New != 3 {
		t.Fatalf("録画 1: %+v %v", got, err)
	}
	got, err = h.Harvest(ctx, Request{RecordedID: 2, VideoFileID: 20, ChannelID: 3269104120, ProgramName: "番組ニ", StartAt: 2_000_000})
	if err != nil || got.Units != 3 || got.New != 2 {
		t.Fatalf("録画 2: %+v %v", got, err)
	}
	// 同じ録画からは 2 度集めない
	if again, _ := h.Harvest(ctx, Request{RecordedID: 2, VideoFileID: 20}); again != got {
		t.Errorf("2 度目: %+v", again)
	}
	// 集め終えた録画でも、CM の検出の結果を作る（解析できなければ失敗にして、あとでやり直させる）
	if _, err := h.Harvest(ctx, Request{RecordedID: 2, VideoFileID: 99}); err == nil {
		t.Error("集め終えた録画の CM を検出しなかった")
	}
	// 録画中は集めず、あとでやり直せる
	if _, err := h.Harvest(ctx, Request{RecordedID: 3, VideoFileID: 30}); !errors.Is(err, ErrRecording) {
		t.Errorf("録画中: %v", err)
	}
	if _, ok := lib.HarvestedRecords()[3]; ok {
		t.Error("録画中の録画を集め終えたことにした")
	}

	entries := lib.Entries()
	if len(entries) != 5 {
		t.Fatalf("CM が %d 本、5 本のはず", len(entries))
	}
	var b *Entry
	for i, e := range entries {
		if e.Airings == 2 {
			b = &entries[i]
		}
		if math.Abs(e.Duration-15) > 0.1 || !e.HasVideo || e.Padding != videoPadding {
			t.Errorf("CM %+v", e)
		}
	}
	if b == nil {
		t.Fatal("2 回流れた CM がない")
	}
	if !slices.Equal(b.Programs, []string{"番組イチ", "番組ニ"}) || !slices.Equal(b.Networks, []int64{32694, 32691}) {
		t.Errorf("流れた番組・局: %+v", b)
	}
	// 録画 1 の 315 秒、録画 2 の 200 秒に流れた
	if b.FirstAiredAt != 1_000_000+315_000 || b.LastAiredAt != 2_000_000+200_000 {
		t.Errorf("流れた時刻: %d〜%d", b.FirstAiredAt, b.LastAiredAt)
	}
	if b.Origin.RecordedID != 1 || math.Abs(b.Origin.Start-315) > 0.1 {
		t.Errorf("切り出した録画: %+v", b.Origin)
	}
	// 依頼のスレッドの上限でエンコードした
	path, _ := lib.File(b.ID, VideoFile)
	if video, err := os.ReadFile(path); err != nil || string(video) != "2" {
		t.Errorf("エンコードのスレッドの上限: %q %v", video, err)
	}

	if _, err := lib.Judge(b.ID, NotCM); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Judge(b.ID, "maybe"); err == nil {
		t.Error("知らない判定を受け付けた")
	}
	if _, ok := lib.File(b.ID, VideoFile); !ok {
		t.Error("映像がない")
	}
	if _, ok := lib.File(b.ID, "../meta.json"); ok {
		t.Error("映像と縮小画像のほかのファイルを返した")
	}

	// 開き直しても、集めた CM と判定と、集め終えた録画が残る
	lib2, err := Open(dir, logger)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(lib2.Entries(), lib.Entries(), func(a, b Entry) bool {
		return a.ID == b.ID && a.Verdict == b.Verdict && a.Airings == b.Airings && slices.Equal(a.Programs, b.Programs)
	}) {
		t.Errorf("開き直した CM が違う:\n%+v\n%+v", lib2.Entries(), lib.Entries())
	}
	if len(lib2.HarvestedRecords()) != 2 {
		t.Errorf("集め終えた録画: %+v", lib2.HarvestedRecords())
	}
	// 開き直したあとも、同じ CM が分かる
	h2 := NewHarvester(lib2, fakeAnalyzer(recs), fakeMedia(recs))
	got, err = h2.Harvest(ctx, Request{RecordedID: 4, VideoFileID: 10, ProgramName: "番組イチ"})
	if err != nil || got.New != 0 || got.Units != 3 {
		t.Errorf("開き直したあと: %+v %v", got, err)
	}
}

func TestHarvestSkipsWithoutLogo(t *testing.T) {
	rec := makeRecording(part{1, 300, false}, part{101, 15, true}, part{102, 15, true}, part{103, 15, true}, part{2, 255, false})
	rec.logo = rec.logo[:100]
	recs := map[int64]recording{10: rec}
	lib, _ := Open(t.TempDir(), slog.New(slog.DiscardHandler))
	got, err := NewHarvester(lib, fakeAnalyzer(recs), fakeMedia(recs)).Harvest(context.Background(), Request{RecordedID: 1, VideoFileID: 10})
	if err != nil || got.Skipped == "" || got.Units != 0 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestUnits(t *testing.T) {
	// 300〜345 秒の CM の区間。320 秒の無音は CM の中の無音（15 秒の倍数に並ばない）
	silences := [][2]float64{{299.6, 300.4}, {314.6, 315.4}, {319.6, 320.4}, {329.6, 330.4}, {344.6, 345.4}}
	got := Units([]cmsignal.Span{{From: 300, To: 345}}, silences, 600)
	want := []cmsignal.Span{{From: 300, To: 315}, {From: 315, To: 330}, {From: 330, To: 345}}
	if !slices.Equal(got, want) {
		t.Errorf("%v、%v のはず", got, want)
	}
	// 録画の端にかかる CM は使わない
	if got := Units([]cmsignal.Span{{From: 0, To: 30}}, [][2]float64{{14.6, 15.4}}, 600); !slices.Equal(got, []cmsignal.Span{{From: 15, To: 30}}) {
		t.Errorf("端: %v", got)
	}
}

// flakyMedia は Audio を failAt 回目から failures 回だけ失敗させる
type flakyMedia struct {
	fakeMedia
	calls, failAt, failures int
}

func (f *flakyMedia) Audio(ctx context.Context, id int64, from, seconds float64) ([]int16, error) {
	f.calls++
	if f.calls >= f.failAt && f.calls < f.failAt+f.failures {
		return nil, errors.New("EPGStation につながらない")
	}
	return f.fakeMedia.Audio(ctx, id, from, seconds)
}

// TestHarvestRetry は、途中で失敗した録画を集め直しても、集め終えた CM を数え直さないことと、
// 何度も失敗する録画はあきらめることを確かめる
func TestHarvestRetry(t *testing.T) {
	recs := map[int64]recording{
		10: makeRecording(part{1, 300, false}, part{101, 15, true}, part{102, 15, true}, part{103, 15, true}, part{2, 255, false}),
	}
	dir := t.TempDir()
	lib, _ := Open(dir, slog.New(slog.DiscardHandler))
	// 3 本目の CM で 1 回だけ失敗する
	media := &flakyMedia{fakeMedia: fakeMedia(recs), failAt: 3, failures: 1}
	h := NewHarvester(lib, fakeAnalyzer(recs), media)
	req := Request{RecordedID: 1, VideoFileID: 10, ProgramName: "番組"}
	if _, err := h.Harvest(context.Background(), req); err == nil {
		t.Fatal("失敗したのに集め終えた")
	}
	if _, ok := lib.HarvestedRecords()[1]; ok {
		t.Fatal("1 回の失敗で、集め終えたことにした")
	}
	got, err := h.Harvest(context.Background(), req)
	if err != nil || got.Units != 3 || got.New != 1 {
		t.Fatalf("集め直し: %+v %v", got, err)
	}
	for _, e := range lib.Entries() {
		if e.Airings != 1 || len(e.Sightings) != 1 {
			t.Errorf("集め直して数え直した: %+v", e)
		}
	}

	// 何度も失敗する録画は、あきらめて集め終えたことにする
	recs[20] = recs[10]
	media.calls, media.failAt, media.failures = 0, 1, 100
	for i := range harvestAttempts {
		got, err := h.Harvest(context.Background(), Request{RecordedID: 2, VideoFileID: 20})
		if i < harvestAttempts-1 && err == nil || i == harvestAttempts-1 && (err != nil || got.Skipped == "") {
			t.Errorf("%d 回目: %+v %v", i+1, got, err)
		}
	}

	// 作っている途中で止まった CM（meta.json がない）は、開き直したときに消す
	if err := os.MkdirAll(filepath.Join(dir, "00000000deadbeef"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "00000000deadbeef")); !os.IsNotExist(err) {
		t.Errorf("途中の CM が残った: %v", err)
	}
}

// TestOpenRemovesBroken は、作りかけの CM（meta.json がない・空）を開くときに消すことを確かめる
func TestOpenRemovesBroken(t *testing.T) {
	dir := t.TempDir()
	for id, meta := range map[string]*string{"0123456789abcdef": nil, "fedcba9876543210": new(string)} {
		if err := os.MkdirAll(filepath.Join(dir, id), 0o755); err != nil {
			t.Fatal(err)
		}
		if meta != nil {
			if err := os.WriteFile(filepath.Join(dir, id, metaFile), []byte(*meta), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := Open(dir, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"0123456789abcdef", "fedcba9876543210"} {
		if _, err := os.Stat(filepath.Join(dir, id)); !os.IsNotExist(err) {
			t.Errorf("%s を消していない: %v", id, err)
		}
	}
}

// raceMedia は、最初の 2 回の Clip を 2 本そろうまで待たせる（同時に集める録画が同じ CM を映像にしている途中を作る）
type raceMedia struct {
	fakeMedia
	mu      sync.Mutex
	clips   int
	barrier sync.WaitGroup
}

func (m *raceMedia) Clip(ctx context.Context, id int64, from, seconds float64, dir string, threads int) error {
	m.mu.Lock()
	m.clips++
	wait := m.clips <= 2
	m.mu.Unlock()
	if wait {
		m.barrier.Done()
		m.barrier.Wait()
	}
	return m.fakeMedia.Clip(ctx, id, from, seconds, dir, threads)
}

// TestHarvestParallel は、2 本の録画を同時に集めて、どちらにも初めて流れた同じ CM を 1 本にまとめることを確かめる
func TestHarvestParallel(t *testing.T) {
	// どちらも CM B で始まる（録画 1 は B・A、録画 2 は B・D）
	recs := map[int64]recording{
		10: makeRecording(part{1, 300, false}, part{102, 15, true}, part{101, 15, true}, part{2, 255, false}),
		20: makeRecording(part{3, 200, false}, part{102, 15, true}, part{104, 15, true}, part{4, 155, false}),
	}
	lib, err := Open(t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	media := &raceMedia{fakeMedia: fakeMedia(recs)}
	media.barrier.Add(2)
	h := NewHarvester(lib, fakeAnalyzer(recs), media)
	var wg sync.WaitGroup
	for _, id := range []int64{1, 2} {
		wg.Go(func() {
			if _, err := h.Harvest(context.Background(), Request{RecordedID: id, VideoFileID: id * 10, ProgramName: strconv.FormatInt(id, 10)}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	entries := lib.Entries()
	if len(entries) != 3 {
		t.Fatalf("CM が %d 本、3 本のはず", len(entries))
	}
	airings := 0
	for _, e := range entries {
		airings += e.Airings
	}
	if airings != 4 {
		t.Errorf("流れた回数の合計: %d、4 のはず", airings)
	}
}
