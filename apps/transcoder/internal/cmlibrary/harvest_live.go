package cmlibrary

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pithos-day/cm-detect/cmsignal"
)

// ライブを見た区間（巻き戻し用のセグメント）からも、録画と同じく CM を集める。
// 番組が終わってから、その番組の時間に残っているセグメントを確保し（Hold）、つながっている区間ごとに
// TS をつなげて見分け方 E で解析する（局ロゴの型は番組の全部の区間から 1 つ覚える）。どの番組を集めるか（録画している番組を除くなど）は server が決める

const (
	// つながっている区間がこれより短ければ集めない（CM を見分けるのに足りない）
	liveMinRun = 5 * time.Minute
	// 前のセグメントとこれより離れていたら、つながっていないとみなす（セグメントを残す側がつながっていないとみなす隙間と同じ）
	liveGap = 1500 * time.Millisecond
	// 番組の始まりからこれより後に区間が始まれば、途中から見た（録画の lateStart と同じ扱い）
	liveLateStart = time.Minute
)

// LiveRequest は、ライブで見た番組 1 本から CM を集める依頼
type LiveRequest struct {
	ChannelID   int64  `json:"channelId"`
	ProgramID   int64  `json:"programId"`
	ProgramName string `json:"programName"`
	// StartAt・EndAt は番組の放送時間（Unix ミリ秒）
	StartAt int64 `json:"startAt"`
	EndAt   int64 `json:"endAt"`
	// Threads は解析とエンコードに使う ffmpeg のスレッドの上限。0 なら ffmpeg に任せる
	Threads int `json:"threads"`
}

// Timeshift は巻き戻し用に残しているセグメント。呼ぶ側が渡す
type Timeshift interface {
	Keys() []string
	Window(key string, from, to time.Time) []Segment
	Hold(key string, from, to time.Time, dir string) ([]HeldSegment, error)
}

// StreamAnalyzer は番組のつながっている区間ごとの TS を流し込んで、録画と同じく手がかりを取り出す（cmsignal.Recorded）。
// 局ロゴの型は全部の区間から 1 つ覚える
type StreamAnalyzer interface {
	AnalyzeStreams(ctx context.Context, parts []func() (io.ReadCloser, error), channelID int64, threads int) ([]cmsignal.Signals, error)
}

// SegmentMedia は TS のセグメントをつなげて読む（FFmpeg）。時刻は 1 本目のセグメントの先頭からの秒数
type SegmentMedia interface {
	SegmentsAudio(ctx context.Context, paths []string, from, seconds float64) ([]int16, error)
	SegmentsClip(ctx context.Context, paths []string, from, seconds float64, dir string, threads int) error
}

type liveDeps struct {
	timeshift Timeshift
	analyzer  StreamAnalyzer
	media     SegmentMedia
	// workDir はセグメントを確保する場所（巻き戻し用のセグメントと同じファイルシステム）
	workDir string
}

// UseLive はライブを見た区間からも集められるようにする
func (h *Harvester) UseLive(ts Timeshift, analyzer StreamAnalyzer, media SegmentMedia, workDir string) {
	h.live = &liveDeps{timeshift: ts, analyzer: analyzer, media: media, workDir: workDir}
}

// ErrNoLive はライブから集められないとき（UseLive していない）
var ErrNoLive = errors.New("ライブから CM を集められません")

// LiveCoverage はチャンネルの巻き戻し用のセグメントが残っている区間（放送時刻の Unix ミリ秒）
type LiveCoverage struct {
	ChannelID int64      `json:"channelId"`
	Ranges    [][2]int64 `json:"ranges"`
}

// Coverage はチャンネルごとの、巻き戻し用のセグメントが残っている区間（画質・音声をまとめる）
func (h *Harvester) Coverage() []LiveCoverage {
	if h.live == nil {
		return []LiveCoverage{}
	}
	byChannel := map[int64][][2]int64{}
	var order []int64
	far := time.Now().Add(24 * time.Hour)
	for _, key := range h.live.timeshift.Keys() {
		ch, ok := keyChannel(key)
		if !ok {
			continue
		}
		if _, seen := byChannel[ch]; !seen {
			order = append(order, ch)
			byChannel[ch] = [][2]int64{}
		}
		segs := h.live.timeshift.Window(key, time.Time{}, far)
		for _, r := range runBounds(segs) {
			byChannel[ch] = append(byChannel[ch], [2]int64{segs[r[0]].Start.UnixMilli(), segs[r[1]-1].End().UnixMilli()})
		}
	}
	out := make([]LiveCoverage, 0, len(order))
	for _, ch := range order {
		out = append(out, LiveCoverage{ChannelID: ch, Ranges: mergeMs(byChannel[ch])})
	}
	return out
}

// keyChannel は Timeshift の key（live:<チャンネル>:<画質>:<音声>）のチャンネル
func keyChannel(key string) (int64, bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 4 || parts[0] != "live" {
		return 0, false
	}
	ch, err := strconv.ParseInt(parts[1], 10, 64)
	return ch, err == nil
}

// mergeMs は区間を始まりの順に並べ、重なるか、離れていても liveGap 以内のものをつなげる
// （となりのセグメント・まとまりの区間は、時刻の丸めで 1 ミリ秒ほど離れる）
func mergeMs(rs [][2]int64) [][2]int64 {
	if len(rs) == 0 {
		return rs
	}
	sorted := slices.Clone(rs)
	slices.SortFunc(sorted, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	out := [][2]int64{sorted[0]}
	for _, r := range sorted[1:] {
		last := &out[len(out)-1]
		if r[0] <= last[1]+liveGap.Milliseconds() {
			last[1] = max(last[1], r[1])
		} else {
			out = append(out, r)
		}
	}
	return out
}

// runBounds は segs をつながっている区間に分ける（[始まり, 終わり) の番号）
func runBounds(segs []Segment) [][2]int {
	var out [][2]int
	for i, s := range segs {
		if i > 0 && !s.Discontinuity && s.Start.Sub(segs[i-1].End()) <= liveGap {
			out[len(out)-1][1] = i + 1
			continue
		}
		out = append(out, [2]int{i, i + 1})
	}
	return out
}

// HarvestLive はライブで見た番組 1 本から CM を集める。集め終えた番組なら、そのときの結果を返す
func (h *Harvester) HarvestLive(ctx context.Context, req LiveRequest) (Harvested, error) {
	if h.live == nil {
		return Harvested{}, ErrNoLive
	}
	if req.ChannelID <= 0 || req.ProgramID <= 0 || req.EndAt <= req.StartAt {
		return Harvested{}, errors.New("channelId・programId・番組の時間が要ります")
	}
	select {
	case h.sem <- struct{}{}:
	case <-ctx.Done():
		return Harvested{}, ctx.Err()
	}
	defer func() { <-h.sem }()
	h.mu.Lock()
	if h.runningLive[req.ProgramID] {
		h.mu.Unlock()
		return Harvested{}, ErrBusy
	}
	h.runningLive[req.ProgramID] = true
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.runningLive, req.ProgramID)
		h.mu.Unlock()
	}()
	l := h.lib
	l.mu.Lock()
	done, ok := l.liveHarvested[req.ProgramID]
	l.mu.Unlock()
	if ok {
		return done, nil
	}
	started := l.now()
	result, err := h.harvestLive(ctx, req)
	if err != nil {
		// 止めたときは、あとでやり直す。ほかの失敗はやり直さない（セグメントはすぐに消えるので）
		if ctx.Err() != nil {
			return Harvested{}, err
		}
		result = Harvested{Skipped: err.Error()}
	}
	result.At = l.now().UnixMilli()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.liveHarvested[req.ProgramID] = result
	if err := l.saveLiveHarvestedLocked(); err != nil {
		return result, err
	}
	l.logger.Info("ライブで見た番組から CM を集めました", "programId", req.ProgramID, "channelId", req.ChannelID,
		"units", result.Units, "new", result.New, "skipped", result.Skipped, "took", l.now().Sub(started).Round(time.Second))
	return result, nil
}

// bestKey は番組の時間にいちばん長く残っている key（同じなら主音声）
func (h *Harvester) bestKey(req LiveRequest) (string, time.Duration) {
	from, to := time.UnixMilli(req.StartAt), time.UnixMilli(req.EndAt)
	var best string
	var bestLen time.Duration
	for _, key := range h.live.timeshift.Keys() {
		if ch, ok := keyChannel(key); !ok || ch != req.ChannelID {
			continue
		}
		var covered time.Duration
		for _, s := range h.live.timeshift.Window(key, from, to) {
			a, b := s.Start, s.End()
			if a.Before(from) {
				a = from
			}
			if b.After(to) {
				b = to
			}
			if b.After(a) {
				covered += b.Sub(a)
			}
		}
		main := strings.HasSuffix(key, ":main")
		if covered > bestLen || (covered == bestLen && covered > 0 && main) {
			best, bestLen = key, covered
		}
	}
	return best, bestLen
}

func (h *Harvester) harvestLive(ctx context.Context, req LiveRequest) (Harvested, error) {
	key, covered := h.bestKey(req)
	if key == "" || covered < liveMinRun {
		return Harvested{Skipped: "見た時間が短い番組です"}, nil
	}
	dir, err := os.MkdirTemp(h.live.workDir, "cmlive-")
	if err != nil {
		return Harvested{}, err
	}
	defer os.RemoveAll(dir)
	held, err := h.live.timeshift.Hold(key, time.UnixMilli(req.StartAt), time.UnixMilli(req.EndAt), dir)
	if errors.Is(err, ErrNotCovered) {
		return Harvested{Skipped: "巻き戻し用の映像が残っていません"}, nil
	}
	if err != nil {
		return Harvested{}, err
	}
	segs := make([]Segment, len(held))
	for i, s := range held {
		segs[i] = s.Segment
	}
	var runs []liveRun
	var parts []func() (io.ReadCloser, error)
	for _, b := range runBounds(segs) {
		r := newLiveRun(held[b[0]:b[1]])
		if time.Duration(r.duration*float64(time.Second)) < liveMinRun {
			continue
		}
		runs = append(runs, r)
		parts = append(parts, r.open)
	}
	if len(runs) == 0 {
		return Harvested{Skipped: "局ロゴを見分けられるほど続けて見ていない番組です"}, nil
	}
	// 変換は番組の途中で何度も切れることがある。区間ごとに局ロゴの型を覚えると、CM のない区間では
	// 話題のテロップをロゴと取り違えて本編を CM にするので、番組の全部の区間をまとめて渡す
	signals, err := h.live.analyzer.AnalyzeStreams(ctx, parts, req.ChannelID, req.Threads)
	if err != nil {
		return Harvested{}, fmt.Errorf("CM の手がかりを解析できません: %w", err)
	}
	result := Harvested{}
	analyzed := false
	for i, r := range runs {
		part, ok, err := h.harvestRun(ctx, req, r, signals[i])
		if err != nil {
			return result, err
		}
		analyzed = analyzed || ok
		result.Units += part.Units
		result.New += part.New
	}
	if !analyzed {
		return Harvested{Skipped: "局ロゴを見分けられるほど続けて見ていない番組です"}, nil
	}
	return result, nil
}

// liveRun はつながっている区間のセグメント。offsets[i] は i 本目の始まりの、区間の先頭からの秒数
type liveRun struct {
	paths    []string
	offsets  []float64
	start    time.Time
	duration float64
}

func newLiveRun(segs []HeldSegment) liveRun {
	r := liveRun{start: segs[0].Start}
	for _, s := range segs {
		r.paths = append(r.paths, s.Path)
		r.offsets = append(r.offsets, r.duration)
		r.duration += s.Duration
	}
	return r
}

// slice は from 秒から seconds 秒を含むセグメントと、その 1 本目から from までの秒数
func (r liveRun) slice(from, seconds float64) ([]string, float64) {
	first, last := 0, len(r.paths)-1
	for i, o := range r.offsets {
		if o <= from {
			first = i
		}
		if o < from+seconds {
			last = i
		}
	}
	return r.paths[first : last+1], from - r.offsets[first]
}

// open は区間のセグメントをつなげた TS を開く
func (r liveRun) open() (io.ReadCloser, error) {
	in, closeAll, err := segments(r.paths)
	if err != nil {
		return nil, err
	}
	return segmentStream{in, closeAll}, nil
}

// segmentStream はつなげたセグメント（segments）を、閉じられる 1 本の TS にしたもの
type segmentStream struct {
	io.Reader
	closeAll func()
}

func (s segmentStream) Close() error {
	s.closeAll()
	return nil
}

// harvestRun はつながっている区間 1 つから、その手がかり（signals）で集める。局ロゴを見分けられなければ ok が false
func (h *Harvester) harvestRun(ctx context.Context, req LiveRequest, r liveRun, signals cmsignal.Signals) (Harvested, bool, error) {
	if float64(len(signals.Logo)) < r.duration*minLogoCoverage {
		return Harvested{}, false, nil
	}
	lateStart := r.start.Sub(time.UnixMilli(req.StartAt)) > liveLateStart
	startAt := r.start.UnixMilli()
	// 番組の時間の外（前後の番組）の CM は、その番組で集める（同じ CM を 2 度数えない）
	var units []cmsignal.Span
	for _, u := range Units(cmsignal.RecordedCM(signals, r.duration, lateStart), signals.Silences, r.duration) {
		if at := startAt + int64(u.From*1000); at >= req.StartAt && at < req.EndAt {
			units = append(units, u)
		}
	}
	// 番組の始まりからの秒数（集めた CM の Origin に残す）
	sinceProgram := float64(startAt-req.StartAt) / 1000
	src := unitSource{
		audio: func(ctx context.Context, from, seconds float64) ([]int16, error) {
			paths, offset := r.slice(from, seconds)
			return h.live.media.SegmentsAudio(ctx, paths, offset, seconds)
		},
		clip: func(ctx context.Context, from, seconds float64, dir string) error {
			paths, offset := r.slice(from, seconds)
			return h.live.media.SegmentsClip(ctx, paths, offset, seconds, dir, req.Threads)
		},
		channelID: req.ChannelID, programName: req.ProgramName, startAt: startAt, duration: r.duration,
		sighting: func(u cmsignal.Span) string {
			return fmt.Sprintf("live%d:%d", req.ChannelID, (startAt+int64(u.From*1000))/1000)
		},
		origin: func(u cmsignal.Span) Origin {
			return Origin{ChannelID: req.ChannelID, ProgramName: req.ProgramName, Live: true, ProgramID: req.ProgramID,
				Start: sinceProgram + u.From, End: sinceProgram + u.To}
		},
	}
	res, err := h.addUnits(ctx, src, units)
	return res, true, err
}
