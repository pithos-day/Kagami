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
	got, base, logo := runLiveLogo(t, nil, 360)
	checkLogo(t, got, base, logo, 0, 360)
}

// TestLiveLogoPrograms は、番組ごとに型を作り、コマの足りない番組は見分けない（前の番組の型を使わない）ことを確かめる
func TestLiveLogoPrograms(t *testing.T) {
	programs := func(base time.Time) ProgramSource {
		return func(_ context.Context, channelID int64, _ time.Time) ([][2]int64, error) {
			if channelID != 300003 {
				t.Errorf("チャンネル %d の番組表を取った", channelID)
			}
			// 5 分半の番組のあとに 30 秒の番組（型を作るコマが足りない）
			b := base.UnixMilli()
			return [][2]int64{{b - time.Hour.Milliseconds(), b + 330_000}, {b + 330_000, b + time.Hour.Milliseconds()}}, nil
		}
	}
	got, base, logo := runLiveLogo(t, programs, 330)
	checkLogo(t, got, base, logo, 0, 330)
}

// runLiveLogo は 6 分のライブを解析し、度合いが want 秒分そろうのを待つ
func runLiveLogo(t *testing.T, programs func(base time.Time) ProgramSource, want int) (LiveSignals, time.Time, []bool) {
	t.Helper()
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
	var source ProgramSource
	if programs != nil {
		source = programs(base)
	}
	l := NewLive(fakeWindow{segs}, run, source, t.TempDir(), store, NewGate(), slog.New(slog.DiscardHandler))
	from, to := base, base.Add(6*time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go l.Run(ctx)
	deadline := time.Now().Add(20 * time.Second)
	var got LiveSignals
	for time.Now().Before(deadline) {
		got = l.Get("k", 300003, from, to)
		n := 0
		for _, s := range got.Logo {
			n += len(s.Scores)
		}
		if !got.Pending && n == want {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return got, base, logo
}

// checkLogo は度合いが from〜to 秒のすべての秒にあり、ロゴの有無に合うことを確かめる
func checkLogo(t *testing.T, got LiveSignals, base time.Time, logo []bool, from, to int) {
	t.Helper()
	n := 0
	for _, s := range got.Logo {
		for i, v := range s.Scores {
			sec := int((s.From-base.UnixMilli())/1000) + i
			if sec < from || sec >= to {
				t.Errorf("%d 秒に度合いがある", sec)
			} else if logo[sec] && v < 0.5 || !logo[sec] && v > 0.2 {
				t.Errorf("%d 秒: %.2f（ロゴ %v）", sec, v, logo[sec])
			}
			n++
		}
	}
	if n != to-from {
		t.Fatalf("度合いが %d 秒分、%d 秒分のはず: %+v", n, to-from, got.Logo)
	}
}
