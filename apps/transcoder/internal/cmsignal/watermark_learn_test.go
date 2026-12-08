package cmsignal

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 作りものの右上の隅（160x90）。背景は毎コマ明るさと傾きが変わるなだらかな面に、弱いノイズを足したもの
type fakeCorner struct {
	// 局のウォーターマーク（半透明の四角の枠と縦棒）を出すか
	watermark func(i int) bool
	// 番組ロゴ（録画ごとに違う場所の、はっきりした枠）の左上の x。負なら出さない
	logoX int
	// 局のテロップの帯（隅の幅いっぱいの線）を出すか
	telop func(i int) bool
}

// 作りもののウォーターマークの範囲（x 112〜145, y 8〜30）
const (
	fakeWX0, fakeWX1 = 112, 146
	fakeWY0, fakeWY1 = 8, 31
)

func (c fakeCorner) frames(seed uint64, n int) [][]uint8 {
	rng := rand.New(rand.NewPCG(seed, 7))
	base := 60 + int(seed%5)*20
	out := make([][]uint8, n)
	for i := range n {
		img := make([]uint8, LogoCornerW*LogoCornerH)
		level, slope := base+rng.IntN(60), rng.Float64()-0.5
		for p := range img {
			img[p] = uint8(level + int(slope*float64(p%LogoCornerW)/2) + rng.IntN(3))
		}
		set := func(x, y, v int) {
			p := y*LogoCornerW + x
			img[p] = uint8(min(255, int(img[p])+v))
		}
		if c.watermark == nil || c.watermark(i) {
			for y := fakeWY0; y < fakeWY1; y++ {
				for x := fakeWX0; x < fakeWX1; x++ {
					frame := y < fakeWY0+2 || y >= fakeWY1-2 || x < fakeWX0+2 || x >= fakeWX1-2
					bar := x >= 127 && x < 130
					if frame || bar {
						set(x, y, 50)
					}
				}
			}
		}
		if c.logoX >= 0 {
			for y := 40; y < 70; y++ {
				for x := c.logoX; x < c.logoX+30; x++ {
					if y < 42 || y >= 68 || x < c.logoX+2 || x >= c.logoX+28 {
						img[y*LogoCornerW+x] = 250
					}
				}
			}
		}
		if c.telop != nil && c.telop(i) {
			for x := 2; x < LogoCornerW-2; x++ {
				for y := 76; y < 79; y++ {
					img[y*LogoCornerW+x] = 240
				}
			}
		}
		out[i] = img
	}
	return out
}

// 30 コマおきに 4 コマ CM（ウォーターマークが消える）
func withCM(i int) bool { return i%30 >= 4 }

// 局のテロップは半分のコマに出る
func halfTelop(i int) bool { return i%2 == 0 }

// stationRecordings は同じ局の違う番組の録画（番組ロゴは録画ごとに違う場所、テロップの帯は共通）
func stationRecordings(watermark func(int) bool) [][][]uint8 {
	var recs [][][]uint8
	for k := range 4 {
		recs = append(recs, fakeCorner{watermark: watermark, logoX: 4 + k*20, telop: halfTelop}.frames(uint64(k+1), LearnFrames))
	}
	return recs
}

func TestLearnWatermark(t *testing.T) {
	tmpl, err := LearnWatermark(stationRecordings(withCM))
	if err != nil {
		t.Fatal(err)
	}
	if len(tmpl.Points) < learnPointsMin {
		t.Fatalf("点が %d", len(tmpl.Points))
	}
	// 点はウォーターマークのまわりだけ（番組ロゴやテロップの帯は入らない）
	for _, pt := range tmpl.Points {
		x, y := int(pt[0]), int(pt[1])
		if x < fakeWX0-2 || x > fakeWX1+1 || y < fakeWY0-2 || y > fakeWY1+1 {
			t.Fatalf("ウォーターマークの外の点 (%d, %d)", x, y)
		}
	}
	// 型を作るのに使っていない録画でも、出ていれば高く、CM では低い
	held := fakeCorner{watermark: withCM, logoX: -1}.frames(99, 60)
	scores := WatermarkScores(rightOnly(held), tmpl)
	for i, s := range scores {
		if withCM(i) && s < 0.6 {
			t.Errorf("%d コマ目は出ているのに %.2f", i, s)
		}
		if !withCM(i) && s > 0.2 {
			t.Errorf("%d コマ目は CM なのに %.2f", i, s)
		}
	}
}

func TestLearnWatermarkRejects(t *testing.T) {
	always := func(int) bool { return true }
	never := func(int) bool { return false }
	cases := []struct {
		name string
		recs [][][]uint8
	}{
		// NHK のように CM がなく、ずっと出ているものは型にしない
		{"出たり消えたりしない", stationRecordings(always)},
		// 番組ロゴは番組ごとに違う場所なので、どの録画にも出ている輪郭がない
		{"ウォーターマークがない", stationRecordings(never)},
		{"録画が 1 本", stationRecordings(withCM)[:1]},
	}
	for _, c := range cases {
		if tmpl, err := LearnWatermark(c.recs); err == nil {
			t.Errorf("%s: 型を作った（%d 点）", c.name, len(tmpl.Points))
		}
	}
}

func TestSampleFrames(t *testing.T) {
	frames := make([]corners, 10)
	for i := range frames {
		frames[i][1] = []uint8{uint8(i)}
	}
	got := SampleFrames(frames, 4)
	want := []uint8{0, 3, 6, 9}
	for i, f := range got {
		if f[0] != want[i] {
			t.Fatalf("%d 番目が %d コマ目、want %d", i, f[0], want[i])
		}
	}
	if len(SampleFrames(frames, 20)) != 10 || SampleFrames(frames, 0) != nil {
		t.Fatal("コマの数より多くは取らない・0 なら取らない")
	}
}

func TestTitleKey(t *testing.T) {
	cases := map[string]string{
		"JNNニュース[字]":    "JNNニュース",
		"JNNニュース[手][字]": "JNNニュース",
		"[新]孤独のグルメ全話イッキ見!【過去作一挙放送】":   "孤独のグルメ全話イッキ見!",
		"金曜ロードショー「シザーハンズ」主演:ジョニー・デップ": "金曜ロードショー",
		"イチモニ! 中継…札幌ドカ雪":              "イチモニ!",
		"情報7daysニュースキャスター[字] ":        "情報7daysニュースキャスター",
		"[字]": "",
	}
	for in, want := range cases {
		if got := TitleKey(in); got != want {
			t.Errorf("TitleKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// 手で作った型のない局（network_id 32690）のチャンネルと、ある局（32691）のチャンネル
const (
	unregisteredChannel = 3269001024
	registeredChannel   = 3269104120
)

func TestWatermarkStore(t *testing.T) {
	dir := t.TempDir()
	logger := slog.New(slog.DiscardHandler)
	s, err := NewWatermarkStore(dir, repoWatermarks(t), logger)
	if err != nil {
		t.Fatal(err)
	}
	recs := stationRecordings(withCM)
	if s.Wants(registeredChannel) || s.Template(registeredChannel) == nil {
		t.Fatal("手で作った型のある局は覚えず、その型を使う")
	}
	// BS（network_id 4）は衛星の局がみな同じ network_id なので覚えない
	if s.Wants(400101) {
		t.Fatal("BS は覚えない")
	}
	if s.Add(unregisteredChannel, 1, "番組A", learnMinFrames-1, recs[0]) {
		t.Fatal("短い録画は使わない")
	}
	if s.Add(unregisteredChannel, 2, "[字]", learnMinFrames, recs[0]) {
		t.Fatal("番組名のない録画は使わない")
	}
	// 同じ番組は 1 本と数える（新しい録画で置き換える）
	for i, title := range []string{"番組A[字]", "番組A[再]", "番組B", "番組C"} {
		if s.Add(unregisteredChannel, int64(10+i), title, learnMinFrames, recs[min(i, 2)]) {
			t.Fatalf("%s で型を作った（違う番組は 3 本）", title)
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "32690", "*.gob.gz"))
	if len(files) != 3 {
		t.Fatalf("残したコマのファイルが %d（同じ番組は置き換える）", len(files))
	}
	if !s.Add(unregisteredChannel, 20, "番組D", learnMinFrames, recs[3]) {
		t.Fatal("違う番組が 4 本そろったのに型を作らない")
	}
	if s.Template(unregisteredChannel) == nil || s.Wants(unregisteredChannel) {
		t.Fatal("覚えた型を使い、もう覚えない")
	}
	if _, err := os.Stat(filepath.Join(dir, "32690")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("型ができたら残したコマは消す")
	}
	// 作り直したら、覚えた型を読む
	s2, err := NewWatermarkStore(dir, nil, logger)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Template(unregisteredChannel); got == nil || len(got.Points) != len(s.Template(unregisteredChannel).Points) {
		t.Fatal("覚えた型を読めない")
	}
}

func TestRecordedLearnsWatermark(t *testing.T) {
	store, err := NewWatermarkStore(t.TempDir(), nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	recs := stationRecordings(withCM)
	calls := make(chan Options, 16)
	run := func(_ context.Context, input []string, opts Options) (Signals, error) {
		calls <- opts
		var id int
		for i := range 4 {
			if input[1] == name(int64(i+1)) {
				id = i
			}
		}
		return Signals{Silences: [][2]float64{}, Cuts: []float64{}, Frames: learnMinFrames, Samples: SampleFrames(rightCorners(recs[id]), opts.Samples)}, nil
	}
	r := NewRecorded(fakeRecordedSource{finished: true}, run, store, NewGate(1), slog.New(slog.DiscardHandler))
	waitReady := func(id int64, title string) Signals {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if state, s, _ := r.Get(context.Background(), id, unregisteredChannel, title); state == Ready {
				return s
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%d が解析できない", id)
		return Signals{}
	}
	next := func() Options {
		t.Helper()
		select {
		case opts := <-calls:
			return opts
		case <-time.After(10 * time.Second):
			t.Fatal("解析しない")
			return Options{}
		}
	}
	for i, title := range []string{"番組A", "番組B", "番組C"} {
		waitReady(int64(i+1), title)
		if opts := next(); opts.Samples != LearnFrames || opts.Watermark != nil {
			t.Fatalf("型のない局はコマを残す: %+v", opts)
		}
	}
	// 4 本目で型を覚え、ウォーターマークを見て解析し直す。前の録画も解析し直す
	waitReady(4, "番組D")
	next()
	if opts := next(); opts.Watermark == nil || opts.Samples != 0 {
		t.Fatalf("型を覚えたら、ウォーターマークを見て解析し直す: %+v", opts)
	}
	waitReady(1, "番組A")
	if opts := next(); opts.Watermark == nil {
		t.Fatal("型を覚える前に解析した録画も、解析し直す")
	}
}

func rightCorners(frames [][]uint8) []corners { return rightOnly(frames) }
