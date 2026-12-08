package cmsignal

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// TestLiveLogo は、まとまりのコマを残し、使えるコマが liveLogoMinFrames に届いたら区切りごとにロゴの型を作って、
// まとまりごとの度合いを返すことを確かめる
func TestLiveLogo(t *testing.T) {
	// 6 分（6 つのまとまり）。区切りの途中から始まらないよう、区切りの頭にそろえる
	base := time.Now().Add(-time.Hour).Truncate(liveLogoBlock)
	var segs []timeshift.Segment
	for i := range int64(180) {
		segs = append(segs, timeshift.Segment{Name: name(i), Start: base.Add(time.Duration(i*2) * time.Second), Duration: 2})
	}
	// 毎分 40〜50 秒が CM（ロゴが消える）
	logo := make([]bool, 400)
	for i := range logo {
		logo[i] = i%60 < 40 || i%60 >= 50
	}
	all := logoFrames(logo)
	run := func(_ context.Context, input []string, opts Options) (Signals, error) {
		if !opts.Corners {
			t.Error("コマを残すところがあれば、隅を見る")
		}
		// 入力の 1 つ目のセグメントの番号から、そのセグメントの時刻のコマを返す
		var first int64
		for _, c := range input[1][len("concat:/seg/"):] {
			if c < '0' || c > '9' {
				break
			}
			first = first*10 + int64(c-'0')
		}
		n := 60
		if first%chunkSegments != 0 {
			n = 62
		}
		start := int(first * 2)
		return Signals{Silences: [][2]float64{}, Cuts: []float64{}, Corners: all[start : start+n]}, nil
	}
	store, _ := NewWatermarkStore("", nil, slog.New(slog.DiscardHandler))
	l := NewLive(fakeWindow{segs}, run, t.TempDir(), store, NewGate(), slog.New(slog.DiscardHandler))
	from, to := base, base.Add(6*time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go l.Run(ctx)
	deadline := time.Now().Add(20 * time.Second)
	var got LiveSignals
	for time.Now().Before(deadline) {
		got = l.Get("k", 0, from, to)
		n := 0
		for _, s := range got.Logo {
			n += len(s.Scores)
		}
		if !got.Pending && n == 360 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	n := 0
	for _, s := range got.Logo {
		for i, v := range s.Scores {
			sec := int((s.From-base.UnixMilli())/1000) + i
			if logo[sec] && v < 0.5 || !logo[sec] && v > 0.2 {
				t.Errorf("%d 秒: %.2f（ロゴ %v）", sec, v, logo[sec])
			}
			n++
		}
	}
	if n != 360 {
		t.Fatalf("度合いが %d 秒分、360 秒分のはず: %+v", n, got.Logo)
	}
}
