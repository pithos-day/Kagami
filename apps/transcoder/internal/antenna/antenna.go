// Package antenna はアンテナの調整のために、チャンネルを選んで受信状況を測る。
//
// 変換（ffmpeg）はせず、Mirakurun から受け取った TS のパケットを数えるだけにする。
// チューナーが 1 本でも使えるよう、測るのは一度に 1 チャンネルだけで、別のチャンネルを選んだら前のものはやめる。
// 画面が状態を聞きに来なくなったら（ページを閉じたなど）、idle のあとでやめてチューナーを返す
package antenna

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
)

// Opener はチャンネルのストリームを開く。応答が返るまでが選局待ち
type Opener func(ctx context.Context, channelID int64) (io.ReadCloser, error)

// Drops は開いたストリームについて、Mirakurun が誤りの印（TEI）が付いていて捨てたパケットの数を返す。
// Mirakurun は TEI の付いたパケットを転送しないので、受け取った TS からは数えられない
type Drops func(ctx context.Context, channelID int64) (int64, bool)

// dropWindow は直近の TEI を数える長さ（受信状況の窓と同じ 10 秒）
const dropWindow = 10 * time.Second

type dropSample struct {
	at    time.Time
	drops int64
}

type Status string

const (
	// Tuning は選局を待っている
	Tuning    Status = "tuning"
	Receiving Status = "receiving"
	Failed    Status = "error"
)

// State は測っているチャンネルの受信状況
type State struct {
	ChannelID int64  `json:"channelId"`
	Status    Status `json:"status"`
	Error     string `json:"error,omitempty"`
	// 受信を始めてからの秒数
	Seconds float64 `json:"seconds"`
	// 直近 10 秒の受信状況
	Signal media.Signal `json:"signal"`
	// 受信を始めてからの合計
	Total media.SignalTotal `json:"total"`
}

// ErrStopped は受信が途中で止まったとき（録画に割り込まれたなど）
var ErrStopped = errors.New("受信が止まりました（録画が優先された可能性があります）")

type probe struct {
	channelID int64
	meter     *media.SignalMeter
	cancel    context.CancelFunc
	lastPoll  time.Time

	mu          sync.Mutex
	receivingAt time.Time
	err         error
	// Mirakurun に聞いた、捨てたパケットの数の記録（古い順）
	samples []dropSample
}

type Prober struct {
	open  Opener
	drops Drops
	// yield はチューナーを空けるため、見る人がいなくて受信を続けているだけの変換を止める
	yield  func(channelID int64)
	idle   time.Duration
	now    func() time.Time
	logger *slog.Logger

	mu    sync.Mutex
	probe *probe
}

// New は Prober を作る。idle の間状態を聞かれなければ測るのをやめる
func New(open Opener, yield func(channelID int64), idle time.Duration, logger *slog.Logger) *Prober {
	return &Prober{open: open, yield: yield, idle: idle, now: time.Now, logger: logger}
}

// SetDrops は TEI を Mirakurun に聞くようにする。設定しなければ受け取った TS の印を数える
func (p *Prober) SetDrops(d Drops) { p.drops = d }

// Poll は channelID の受信状況を返す。まだ測っていなければ測り始める（ほかのチャンネルを測っていればやめる）。
// 失敗していたら、その結果を返して片付ける（次に聞かれたら測り直す）
func (p *Prober) Poll(channelID int64) State {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.probe != nil && p.probe.channelID != channelID {
		p.stopLocked()
	}
	if p.probe == nil {
		p.startLocked(channelID)
	}
	pr := p.probe
	pr.lastPoll = p.now()
	state := p.stateOf(pr)
	if state.Status == Failed {
		p.stopLocked()
	}
	return state
}

// Stop は channelID を測っていればやめる
func (p *Prober) Stop(channelID int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.probe != nil && p.probe.channelID == channelID {
		p.stopLocked()
	}
}

// Run は ctx が終わるまで、聞かれなくなった測定をやめる
func (p *Prober) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			p.mu.Lock()
			if p.probe != nil {
				p.stopLocked()
			}
			p.mu.Unlock()
			return
		case <-t.C:
			p.Expire()
		}
	}
}

// Expire は idle の間聞かれなかった測定をやめる
func (p *Prober) Expire() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.probe != nil && p.now().Sub(p.probe.lastPoll) > p.idle {
		p.logger.Info("受信状況を聞かれなくなったので、測るのをやめます", "channelId", p.probe.channelID)
		p.stopLocked()
	}
}

func (p *Prober) startLocked(channelID int64) {
	if p.yield != nil {
		p.yield(channelID)
	}
	ctx, cancel := context.WithCancel(context.Background())
	pr := &probe{channelID: channelID, meter: media.NewSignalMeter(), cancel: cancel}
	p.probe = pr
	p.logger.Info("受信状況を測り始めます", "channelId", channelID)
	go func() {
		err := p.receive(ctx, pr)
		if ctx.Err() != nil {
			return
		}
		pr.mu.Lock()
		pr.err = err
		pr.mu.Unlock()
	}()
}

func (p *Prober) receive(ctx context.Context, pr *probe) error {
	body, err := p.open(ctx, pr.channelID)
	if err != nil {
		return err
	}
	defer body.Close()
	pr.mu.Lock()
	pr.receivingAt = p.now()
	pr.mu.Unlock()
	if p.drops != nil {
		go p.sampleDrops(ctx, pr)
	}
	// 放送は途切れないので、読み終わるのは止められたか受信が止まったとき
	_, _ = io.Copy(io.Discard, pr.meter.Reader(body))
	return ErrStopped
}

// sampleDrops は受信している間、Mirakurun が捨てたパケットの数を 1 秒ごとに記録する
func (p *Prober) sampleDrops(ctx context.Context, pr *probe) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		n, ok := p.drops(ctx, pr.channelID)
		if !ok {
			continue
		}
		now := p.now()
		pr.mu.Lock()
		pr.samples = append(pr.samples, dropSample{at: now, drops: n})
		// 窓の始まりを求めるのに要る分だけ残す
		for len(pr.samples) > 2 && !pr.samples[1].at.After(now.Add(-dropWindow)) {
			pr.samples = pr.samples[1:]
		}
		pr.mu.Unlock()
	}
}

// teiFromSamples は記録から、直近 dropWindow と受信を始めてからの TEI を求める。記録がなければ false
func teiFromSamples(samples []dropSample, now time.Time) (window, total int64, ok bool) {
	if len(samples) == 0 {
		return 0, 0, false
	}
	last := samples[len(samples)-1]
	// 窓の始まりより前の最後の記録からの増え方。まだ窓の長さだけ受信していなければ、受信を始めてからの全部
	var base int64
	for _, s := range samples {
		if s.at.After(now.Add(-dropWindow)) {
			break
		}
		base = s.drops
	}
	return last.drops - base, last.drops, true
}

func (p *Prober) stopLocked() {
	p.probe.cancel()
	p.probe = nil
}

func (p *Prober) stateOf(pr *probe) State {
	pr.mu.Lock()
	receivingAt, err := pr.receivingAt, pr.err
	samples := append([]dropSample(nil), pr.samples...)
	pr.mu.Unlock()
	s := State{ChannelID: pr.channelID, Status: Tuning}
	switch {
	case err != nil:
		s.Status, s.Error = Failed, err.Error()
	case !receivingAt.IsZero():
		s.Status = Receiving
	}
	if !receivingAt.IsZero() {
		s.Seconds = p.now().Sub(receivingAt).Seconds()
		s.Signal = pr.meter.Signal()
		s.Total = pr.meter.Total()
		if window, total, ok := teiFromSamples(samples, p.now()); ok {
			s.Signal.TEI, s.Total.TEI = window, total
		}
	}
	return s
}
