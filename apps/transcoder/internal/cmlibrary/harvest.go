package cmlibrary

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/atomicfile"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmsignal"
)

const (
	// 指紋を作るときの、CM の前後の余白（秒）。山を探すときに端の音も見るため
	printPadding = 2.0
	// 映像の前後の余白（秒）。人が切れ目のずれを確かめられるように
	videoPadding = 1.0
	// 局ロゴの度合いが録画のこの割合に満たなければ（映像が壊れている・ロゴがない局）、集めない
	minLogoCoverage = 0.9
	// 同じ CM とみなす、始まりのずれ（秒）と長さの違い（秒）
	sameOffset   = 1.0
	sameDuration = 1.0
	// 同じ CM とみなすのに要る、そろったハッシュの割合（指紋の数に対して）。
	// 実際の録画で、同じ CM どうしは 9% 以上、同じ会社の違う CM（ジングルやロゴが同じ）は 1〜4% だった
	sameMinFraction = 0.05
	// 録画から集めるのに失敗しても、この回数まではやり直す（EPGStation につながらないときなど）
	harvestAttempts = 3
	// MaxParallel は同時に集める録画の数の上限（server の CM の設定の上限と同じ）
	MaxParallel = 4
)

// Request は録画 1 本から CM を集める依頼
type Request struct {
	RecordedID  int64  `json:"recordedId"`
	VideoFileID int64  `json:"videoFileId"`
	ChannelID   int64  `json:"channelId"`
	ProgramName string `json:"programName"`
	// StartAt は録画ファイルの始まりの放送時刻（Unix ミリ秒）
	StartAt int64 `json:"startAt"`
	// Threads は解析とエンコードに使う ffmpeg のスレッドの上限（CPU を使いすぎないように）。0 なら ffmpeg に任せる
	Threads int `json:"threads"`
}

// Analyzer は録画の CM の手がかり（cmsignal.Recorded）
type Analyzer interface {
	Wait(ctx context.Context, videoFileID, channelID int64, title string, threads int) (cmsignal.Signals, error)
}

// Media は録画ファイルを読む
type Media interface {
	// Duration は録画ファイルの長さ（秒）
	Duration(ctx context.Context, videoFileID int64) (float64, error)
	// Audio は from 秒から seconds 秒の音（cmprint.SampleRate のモノラル）
	Audio(ctx context.Context, videoFileID int64, from, seconds float64) ([]int16, error)
	// Clip は from 秒から seconds 秒の映像（VideoFile）と縮小画像（ThumbnailFile）を dir に作る。
	// threads は ffmpeg のスレッドの上限（0 なら ffmpeg に任せる）
	Clip(ctx context.Context, videoFileID int64, from, seconds float64, dir string, threads int) error
}

// Harvester は録画から CM を集める。同時に MaxParallel 本まで（何本にするかは server が決める）
type Harvester struct {
	lib      *Library
	analyzer Analyzer
	media    Media
	sem      chan struct{}
	mu       sync.Mutex
	// running は集めている録画（同じ録画を 2 本同時に集めない）
	running map[int64]bool
	// failures は録画ごとの失敗した回数（再起動したら数え直す）
	failures map[int64]int
	// live はライブを見た区間から集めるのに使うもの（UseLive）。runningLive は集めている番組
	live        *liveDeps
	runningLive map[int64]bool
}

func NewHarvester(lib *Library, analyzer Analyzer, media Media) *Harvester {
	return &Harvester{lib: lib, analyzer: analyzer, media: media, sem: make(chan struct{}, MaxParallel),
		running: map[int64]bool{}, failures: map[int64]int{}, runningLive: map[int64]bool{}}
}

// ErrBusy はその録画をもう集めているとき
var ErrBusy = errors.New("この録画はもう集めています")

// ErrRecording は録画中で、まだ集めないとき
var ErrRecording = cmsignal.ErrRecording

// Harvest は録画 1 本から CM を集める。集め終えた録画なら、そのときの結果を返す
func (h *Harvester) Harvest(ctx context.Context, req Request) (Harvested, error) {
	if req.RecordedID <= 0 || req.VideoFileID <= 0 {
		return Harvested{}, errors.New("recordedId と videoFileId が要ります")
	}
	select {
	case h.sem <- struct{}{}:
	case <-ctx.Done():
		return Harvested{}, ctx.Err()
	}
	defer func() { <-h.sem }()
	h.mu.Lock()
	if h.running[req.RecordedID] {
		h.mu.Unlock()
		return Harvested{}, ErrBusy
	}
	h.running[req.RecordedID] = true
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.running, req.RecordedID)
		h.mu.Unlock()
	}()
	l := h.lib
	l.mu.Lock()
	done, ok := l.harvested[req.RecordedID]
	l.mu.Unlock()
	if ok {
		// 集め終えていても、CM の検出の結果がなければ（前の版で集めた録画）解析だけする。あれば解析し直さない
		if _, err := h.analyzer.Wait(ctx, req.VideoFileID, req.ChannelID, req.ProgramName, req.Threads); err != nil {
			return Harvested{}, fmt.Errorf("CM の手がかりを解析できません: %w", err)
		}
		return done, nil
	}
	started := l.now()
	result, err := h.harvest(ctx, req)
	if err != nil {
		// 録画中と、止めたときは、あとでやり直す。ほかの失敗も何度かはやり直す
		// （途中まで集めた CM は、やり直しても数え直さない）
		if errors.Is(err, ErrRecording) || ctx.Err() != nil {
			return Harvested{}, err
		}
		h.mu.Lock()
		h.failures[req.RecordedID]++
		retry := h.failures[req.RecordedID] < harvestAttempts
		h.mu.Unlock()
		if retry {
			return Harvested{}, err
		}
		result = Harvested{Skipped: err.Error()}
	}
	h.mu.Lock()
	delete(h.failures, req.RecordedID)
	h.mu.Unlock()
	result.At = l.now().UnixMilli()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.harvested[req.RecordedID] = result
	if err := l.saveHarvestedLocked(); err != nil {
		return result, err
	}
	l.logger.Info("録画から CM を集めました", "recordedId", req.RecordedID, "videoFileId", req.VideoFileID,
		"units", result.Units, "new", result.New, "skipped", result.Skipped, "took", l.now().Sub(started).Round(time.Second))
	return result, nil
}

func (h *Harvester) harvest(ctx context.Context, req Request) (Harvested, error) {
	signals, err := h.analyzer.Wait(ctx, req.VideoFileID, req.ChannelID, req.ProgramName, req.Threads)
	if err != nil {
		return Harvested{}, fmt.Errorf("CM の手がかりを解析できません: %w", err)
	}
	duration, err := h.media.Duration(ctx, req.VideoFileID)
	if err != nil {
		return Harvested{}, err
	}
	if float64(len(signals.Logo)) < duration*minLogoCoverage {
		return Harvested{Skipped: "局ロゴを見分けられない録画です"}, nil
	}
	src := unitSource{
		audio: func(ctx context.Context, from, seconds float64) ([]int16, error) {
			return h.media.Audio(ctx, req.VideoFileID, from, seconds)
		},
		clip: func(ctx context.Context, from, seconds float64, dir string) error {
			return h.media.Clip(ctx, req.VideoFileID, from, seconds, dir, req.Threads)
		},
		channelID: req.ChannelID, programName: req.ProgramName, startAt: req.StartAt, duration: duration,
		sighting: func(u cmsignal.Span) string { return fmt.Sprintf("%d:%.0f", req.RecordedID, u.From) },
		origin: func(u cmsignal.Span) Origin {
			return Origin{RecordedID: req.RecordedID, VideoFileID: req.VideoFileID, ChannelID: req.ChannelID,
				ProgramName: req.ProgramName, Start: u.From, End: u.To}
		},
	}
	units := Units(cmsignal.RecordedCM(signals, duration, false), signals.Silences, duration)
	return h.addUnits(ctx, src, units)
}

// unitSource は CM 1 本ずつを集めるときに読むところ（録画ファイルか、巻き戻し用のセグメント）。時刻はその先頭からの秒数
type unitSource struct {
	// audio は from 秒から seconds 秒の音（cmprint.SampleRate のモノラル）
	audio func(ctx context.Context, from, seconds float64) ([]int16, error)
	// clip は from 秒から seconds 秒の映像（VideoFile）と縮小画像（ThumbnailFile）を dir に作る
	clip        func(ctx context.Context, from, seconds float64, dir string) error
	channelID   int64
	programName string
	// startAt は先頭の放送時刻（Unix ミリ秒）、duration は長さ（秒）
	startAt  int64
	duration float64
	// sighting は CM の流れたところ（同じところを集め直しても数え直さない）
	sighting func(u cmsignal.Span) string
	origin   func(u cmsignal.Span) Origin
}

// addUnits は CM 1 本ずつを集める
func (h *Harvester) addUnits(ctx context.Context, src unitSource, units []cmsignal.Span) (Harvested, error) {
	result := Harvested{Units: len(units)}
	for _, u := range units {
		isNew, err := h.addUnit(ctx, src, u)
		if err != nil {
			return result, err
		}
		if isNew {
			result.New++
		}
	}
	return result, nil
}

// unitPrint は CM 1 本の指紋（時刻は CM の始まりからのコマ）
func (h *Harvester) unitPrint(ctx context.Context, src unitSource, u cmsignal.Span) ([]cmprint.Hash, error) {
	from := math.Max(0, u.From-printPadding)
	to := math.Min(src.duration, u.To+printPadding)
	pcm, err := src.audio(ctx, from, to-from)
	if err != nil {
		return nil, err
	}
	shift := int32(math.Round((u.From - from) * cmprint.FramesPerSecond))
	frames := (u.To - u.From) * cmprint.FramesPerSecond
	var out []cmprint.Hash
	for _, x := range cmprint.FromPCM(pcm) {
		if t := x.T - shift; t >= 0 && float64(t) < frames {
			out = append(out, cmprint.Hash{Hash: x.Hash, T: t})
		}
	}
	return out, nil
}

// addUnit は CM 1 本を集める。集めた CM と同じなら流れた番組を足し、新しければ映像も残す。新しければ true
func (h *Harvester) addUnit(ctx context.Context, src unitSource, u cmsignal.Span) (bool, error) {
	print, err := h.unitPrint(ctx, src, u)
	if err != nil {
		return false, err
	}
	l := h.lib
	airedAt := src.startAt + int64(math.Round(u.From*1000))
	program := cmsignal.TitleKey(src.programName)
	network := src.channelID / 100000
	length := u.To - u.From
	sighting := src.sighting(u)

	l.mu.Lock()
	if it := l.sameLocked(print, length); it != nil {
		defer l.mu.Unlock()
		return false, l.addSightingLocked(it, sighting, program, network, airedAt)
	}
	l.mu.Unlock()

	e := Entry{
		ID: newID(), PrintVersion: cmprint.Version, Duration: length, Airings: 1,
		FirstAiredAt: airedAt, LastAiredAt: airedAt, CreatedAt: l.now().UnixMilli(),
		Origin:   src.origin(u),
		Programs: []string{}, Networks: []int64{}, Sightings: []string{sighting},
	}
	if program != "" {
		e.Programs = append(e.Programs, program)
	}
	if network > 0 {
		e.Networks = append(e.Networks, network)
	}
	dir := filepath.Join(l.dir, e.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	if err := atomicfile.Write(filepath.Join(dir, printFile), encodePrint(print)); err != nil {
		return false, err
	}
	from := math.Max(0, u.From-videoPadding)
	to := math.Min(src.duration, u.To+videoPadding)
	if err := src.clip(ctx, from, to-from, dir); err != nil {
		if ctx.Err() != nil {
			_ = os.RemoveAll(dir)
			return false, ctx.Err()
		}
		// 映像がなくても指紋は使える
		l.logger.Warn("CM の映像を作れません", "id", e.ID, "program", src.programName, "err", err)
	} else {
		e.HasVideo = true
		e.Padding = u.From - from
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// 映像を作っているあいだに、同時に集めているほかの録画が同じ CM を足していれば、そちらにまとめる
	if it := l.sameLocked(print, length); it != nil {
		_ = os.RemoveAll(dir)
		return false, l.addSightingLocked(it, sighting, program, network, airedAt)
	}
	if err := l.saveEntryLocked(e); err != nil {
		_ = os.RemoveAll(dir)
		return false, err
	}
	l.addLocked(e, print)
	return true, nil
}

// addSightingLocked は集めた CM の it に、流れたこと（sighting）を足す。もう足してあれば何もしない（途中で止まった録画を集め直した）
func (l *Library) addSightingLocked(it *item, sighting, program string, network, airedAt int64) error {
	e := it.entry
	if slices.Contains(e.Sightings, sighting) {
		return nil
	}
	e.Sightings = append(slices.Clone(e.Sightings), sighting)
	e.Airings = len(e.Sightings)
	if program != "" && !slices.Contains(e.Programs, program) {
		e.Programs = append(slices.Clone(e.Programs), program)
	}
	if network > 0 && !slices.Contains(e.Networks, network) {
		e.Networks = append(slices.Clone(e.Networks), network)
	}
	e.FirstAiredAt = min(e.FirstAiredAt, airedAt)
	e.LastAiredAt = max(e.LastAiredAt, airedAt)
	if err := l.saveEntryLocked(e); err != nil {
		return err
	}
	it.entry = e
	return nil
}

// sameLocked は print と同じ CM（始まりがそろい、長さが同じ）。なければ nil
func (l *Library) sameLocked(print []cmprint.Hash, length float64) *item {
	minVotes := max(cmprint.MinVotes, int(math.Ceil(float64(len(print))*sameMinFraction)))
	for _, m := range l.index.Match(print, minVotes) {
		it := l.items[l.byKey[m.ID]]
		if it == nil {
			continue
		}
		if math.Abs(float64(m.Offset)/cmprint.FramesPerSecond) <= sameOffset && math.Abs(it.entry.Duration-length) <= sameDuration {
			l.logger.Debug("同じ CM とみなしました", "id", it.entry.ID, "votes", m.Votes, "hashes", len(print))
			return it
		}
	}
	return nil
}
