package cmsignal

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	// 録画 1 本を解析する時間の上限（2 時間の TS で 45 秒ほど）
	recordedTimeout = 15 * time.Minute
	// 解析できなかった録画は、しばらくやり直さない
	recordedRetryAfter = 10 * time.Minute
	// 覚えておく録画の数。超えたら古いものから忘れる（再起動しても忘れる。解析し直せばよい）
	recordedKeep = 64
)

// State は解析の状態
type State string

const (
	Ready   State = "ready"
	Pending State = "pending"
	Failed  State = "failed"
	// 録画中で、まだ解析しない（ファイルが伸びていく）
	Recording State = "recording"
)

// RecordedSource は録画ファイルを読むためのもの
type RecordedSource interface {
	// Input は videoFileID の録画ファイルを読む ffmpeg の入力（-i まで）
	Input(videoFileID int64) []string
	// Finished は録画が終わっているか
	Finished(ctx context.Context, videoFileID int64) bool
}

// Runner は手がかりを取り出す（Analyzer.Run）
type Runner func(ctx context.Context, input []string, opts Options) (Signals, error)

type recordedEntry struct {
	state   State
	signals Signals
	err     string
	at      time.Time
}

// Recorded は録画ファイルの手がかりを 1 本ずつ解析して覚えておく
type Recorded struct {
	src    RecordedSource
	run    Runner
	gate   *Gate
	logger *slog.Logger
	now    func() time.Time

	mu      sync.Mutex
	entries map[int64]*recordedEntry
	order   []int64
}

func NewRecorded(src RecordedSource, run Runner, gate *Gate, logger *slog.Logger) *Recorded {
	return &Recorded{src: src, run: run, gate: gate, logger: logger, now: time.Now, entries: map[int64]*recordedEntry{}}
}

// Get は videoFileID の手がかり。まだなければ解析を始めて Pending を返す。
// channelID は録画のチャンネル（局のウォーターマークの型を選ぶ。0 なら見ない）
func (r *Recorded) Get(ctx context.Context, videoFileID, channelID int64) (State, Signals, string) {
	r.mu.Lock()
	e, ok := r.entries[videoFileID]
	if ok && !(e.state == Failed && r.now().Sub(e.at) > recordedRetryAfter) {
		state, signals, err := e.state, e.signals, e.err
		r.mu.Unlock()
		return state, signals, err
	}
	r.mu.Unlock()
	// 録画中のファイルは伸びていくので解析しない（覚えておかず、終わってから聞かれたら解析する）
	if !r.src.Finished(ctx, videoFileID) {
		return Recording, Signals{}, ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.entries[videoFileID]; ok && e.state == Pending {
		return Pending, Signals{}, ""
	}
	if _, ok := r.entries[videoFileID]; !ok {
		r.order = append(r.order, videoFileID)
	}
	r.entries[videoFileID] = &recordedEntry{state: Pending, at: r.now()}
	r.pruneLocked()
	go r.analyze(videoFileID, channelID)
	return Pending, Signals{}, ""
}

func (r *Recorded) analyze(videoFileID, channelID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), recordedTimeout)
	defer cancel()
	started := r.now()
	var signals Signals
	err := r.gate.Do(ctx, func() error {
		var err error
		signals, err = r.run(ctx, r.src.Input(videoFileID), Options{KeyframesOnly: true, Logo: true, Watermark: Watermark(channelID)})
		return err
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	e := &recordedEntry{state: Ready, signals: signals, at: r.now()}
	if err != nil {
		r.logger.Warn("CM の手がかりを解析できません", "videoFileId", videoFileID, "err", err)
		e = &recordedEntry{state: Failed, err: err.Error(), at: r.now()}
	} else {
		r.logger.Info("CM の手がかりを解析しました", "videoFileId", videoFileID,
			"silences", len(signals.Silences), "cuts", len(signals.Cuts), "logo", len(signals.Logo) > 0, "watermark", len(signals.Watermark) > 0, "took", r.now().Sub(started).Round(time.Millisecond))
	}
	// 解析している間に忘れたものは覚えない
	if _, ok := r.entries[videoFileID]; ok {
		r.entries[videoFileID] = e
	}
}

// pruneLocked は覚えておく数を超えた分を、古いものから忘れる
func (r *Recorded) pruneLocked() {
	for len(r.order) > recordedKeep {
		delete(r.entries, r.order[0])
		r.order = r.order[1:]
	}
}

// Gate は解析の ffmpeg を 1 つずつ動かす（録画とライブで共有し、視聴の変換を邪魔しないようにする）
type Gate struct{ ch chan struct{} }

func NewGate() *Gate { return &Gate{ch: make(chan struct{}, 1)} }

// Do は順番を待ってから f を動かす。待っている間に ctx が終わったら ctx のエラーを返す
func (g *Gate) Do(ctx context.Context, f func() error) error {
	select {
	case g.ch <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-g.ch }()
	return f()
}
