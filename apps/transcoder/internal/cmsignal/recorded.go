package cmsignal

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"time"
)

const (
	// 録画 1 本を解析する時間の上限（2 時間の TS で 45 秒ほど）
	recordedTimeout = 15 * time.Minute
	// 解析できなかった録画は、しばらくやり直さない
	recordedRetryAfter = 10 * time.Minute
	// Wait が解析の終わりを確かめる間隔
	recordedPoll = 2 * time.Second
	// メモリに覚えておく録画の数。超えたら古いものから忘れる（UseCache ならディスクから読み直す）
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
	// network は録画の局（局のウォーターマークの型を覚えたら、その局の録画を解析し直す）
	network int64
	state   State
	signals Signals
	err     string
	at      time.Time
}

// Recorded は録画ファイルの手がかりを 1 本ずつ解析して覚えておく
type Recorded struct {
	src        RecordedSource
	run        Runner
	watermarks *WatermarkStore
	gate       *Gate
	logger     *slog.Logger
	now        func() time.Time

	// cacheDir があれば、解析した手がかりをディスクに残す（UseCache）
	cacheDir string

	mu      sync.Mutex
	entries map[int64]*recordedEntry
	order   []int64
}

func NewRecorded(src RecordedSource, run Runner, watermarks *WatermarkStore, gate *Gate, logger *slog.Logger) *Recorded {
	return &Recorded{src: src, run: run, watermarks: watermarks, gate: gate, logger: logger, now: time.Now, entries: map[int64]*recordedEntry{}}
}

// Get は videoFileID の手がかり。まだなければ解析を始めて Pending を返す。
// channelID は録画のチャンネル（局のウォーターマークの型を選ぶ。0 なら見ない）。
// title は番組名（型のない局で、型を覚えるのに使う。同じ番組の録画を 1 本と数える）
func (r *Recorded) Get(ctx context.Context, videoFileID, channelID int64, title string) (State, Signals, string) {
	return r.get(ctx, videoFileID, channelID, title, 0)
}

// get は Get と同じ。threads は解析を始めるときの ffmpeg のスレッドの上限（Options.Threads）
func (r *Recorded) get(ctx context.Context, videoFileID, channelID int64, title string, threads int) (State, Signals, string) {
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
	cached, hit := r.loadCached(videoFileID, channelID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.entries[videoFileID]; ok && e.state == Pending {
		return Pending, Signals{}, ""
	}
	// 前に解析して残した手がかりがあれば、解析し直さない
	if hit {
		if _, ok := r.entries[videoFileID]; !ok {
			r.order = append(r.order, videoFileID)
		}
		r.entries[videoFileID] = &recordedEntry{network: networkOf(channelID), state: Ready, signals: cached, at: r.now()}
		r.pruneLocked()
		return Ready, cached, ""
	}
	if _, ok := r.entries[videoFileID]; !ok {
		r.order = append(r.order, videoFileID)
	}
	r.entries[videoFileID] = &recordedEntry{network: networkOf(channelID), state: Pending, at: r.now()}
	r.pruneLocked()
	go r.analyze(videoFileID, channelID, title, threads)
	return Pending, Signals{}, ""
}

// Peek は videoFileID の手がかりを、解析を始めずに返す（覚えている・残したものだけ）。
// まだなければ Pending（CM を集めるときに解析する。録画を開いただけでは解析しない）。
// channelID が 0 なら、残したときのチャンネルを使う
func (r *Recorded) Peek(videoFileID, channelID int64) (State, Signals, string) {
	r.mu.Lock()
	if e, ok := r.entries[videoFileID]; ok {
		state, signals, err := e.state, e.signals, e.err
		r.mu.Unlock()
		return state, signals, err
	}
	r.mu.Unlock()
	cached, hit := r.loadCached(videoFileID, channelID)
	if !hit {
		return Pending, Signals{}, ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.entries[videoFileID]; !ok {
		r.order = append(r.order, videoFileID)
		r.entries[videoFileID] = &recordedEntry{network: networkOf(channelID), state: Ready, signals: cached, at: r.now()}
		r.pruneLocked()
	}
	return Ready, cached, ""
}

// ErrRecording は録画中で解析しないとき
var ErrRecording = errors.New("録画中です")

// Wait は videoFileID の手がかりを、解析が終わるまで待って返す（Get と同じく、まだなければ解析を始める）。
// threads は解析を始めるときの ffmpeg のスレッドの上限（裏で集めるとき。0 なら ffmpeg に任せる）
func (r *Recorded) Wait(ctx context.Context, videoFileID, channelID int64, title string, threads int) (Signals, error) {
	for {
		state, signals, msg := r.get(ctx, videoFileID, channelID, title, threads)
		switch state {
		case Ready:
			return signals, nil
		case Failed:
			return Signals{}, errors.New(msg)
		case Recording:
			return Signals{}, ErrRecording
		}
		select {
		case <-ctx.Done():
			return Signals{}, ctx.Err()
		case <-time.After(recordedPoll):
		}
	}
}

// AnalyzeStream は TS（巻き戻し用のセグメントをつなげたもの）を流し込んで、録画と同じく手がかりを取り出す（覚えておかない）。
// 時刻は ts の先頭からの秒数。channelID の局のウォーターマークの型があれば使う（ここでは型を覚えない）
func (r *Recorded) AnalyzeStream(ctx context.Context, ts io.Reader, channelID int64, threads int) (Signals, error) {
	opts := Options{KeyframesOnly: true, Logo: true, Watermark: r.watermarks.Template(channelID), Threads: threads, Stdin: ts}
	var signals Signals
	err := r.gate.Do(ctx, func() error {
		var err error
		signals, err = r.run(ctx, []string{"-f", "mpegts", "-i", "pipe:0"}, opts)
		return err
	})
	signals.Samples = nil
	return signals, err
}

func (r *Recorded) analyze(videoFileID, channelID int64, title string, threads int) {
	ctx, cancel := context.WithTimeout(context.Background(), recordedTimeout)
	defer cancel()
	started := r.now()
	opts := Options{KeyframesOnly: true, Logo: true, Watermark: r.watermarks.Template(channelID), Threads: threads}
	if r.watermarks.Wants(channelID) {
		opts.Samples = LearnFrames
	}
	var signals Signals
	err := r.gate.Do(ctx, func() error {
		var err error
		signals, err = r.run(ctx, r.src.Input(videoFileID), opts)
		return err
	})
	// 型のない局なら、コマを残して型を覚える。覚えたら、その局のほかの録画は解析し直す（ウォーターマークを見るため）
	learned := err == nil && len(signals.Samples) > 0 &&
		r.watermarks.Add(channelID, videoFileID, title, signals.Frames, signals.Samples)
	signals.Samples = nil
	if err == nil && !learned {
		r.saveCached(videoFileID, channelID, opts.Watermark, signals)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if learned {
		r.forgetNetworkLocked(networkOf(channelID))
		go r.analyze(videoFileID, channelID, title, threads)
		r.entries[videoFileID] = &recordedEntry{network: networkOf(channelID), state: Pending, at: r.now()}
		r.order = append(r.order, videoFileID)
		return
	}
	e := &recordedEntry{network: networkOf(channelID), state: Ready, signals: signals, at: r.now()}
	if err != nil {
		r.logger.Warn("CM の手がかりを解析できません", "videoFileId", videoFileID, "err", err)
		e = &recordedEntry{network: networkOf(channelID), state: Failed, err: err.Error(), at: r.now()}
	} else {
		r.logger.Info("CM の手がかりを解析しました", "videoFileId", videoFileID,
			"silences", len(signals.Silences), "cuts", len(signals.Cuts), "logo", len(signals.Logo) > 0, "watermark", len(signals.Watermark) > 0, "took", r.now().Sub(started).Round(time.Millisecond))
	}
	// 解析している間に忘れたものは覚えない
	if _, ok := r.entries[videoFileID]; ok {
		r.entries[videoFileID] = e
	}
}

// forgetNetworkLocked は network の局の録画を忘れる（次に聞かれたら解析し直す）
func (r *Recorded) forgetNetworkLocked(network int64) {
	r.order = slices.DeleteFunc(r.order, func(id int64) bool {
		if e, ok := r.entries[id]; ok && e.network == network {
			delete(r.entries, id)
			return true
		}
		return false
	})
}

// pruneLocked は覚えておく数を超えた分を、古いものから忘れる
func (r *Recorded) pruneLocked() {
	for len(r.order) > recordedKeep {
		delete(r.entries, r.order[0])
		r.order = r.order[1:]
	}
}

// Gate は解析の ffmpeg を同時に n 個まで動かす（視聴の変換を邪魔しないようにする）
type Gate struct{ ch chan struct{} }

func NewGate(n int) *Gate { return &Gate{ch: make(chan struct{}, n)} }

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
