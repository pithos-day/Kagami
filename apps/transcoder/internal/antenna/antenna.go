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

// Usage は開いたストリームについて、Mirakurun が誤りの印（TEI）が付いていて捨てたパケットの数と、受信しているチューナーを返す。
// Mirakurun は TEI の付いたパケットを転送しないので、受け取った TS からは数えられない
type Usage func(ctx context.Context, channelID int64) (media.ServiceUsage, bool)

// CN はチューナーの C/N（dB）を返す。読めなければ false
type CN func(ctx context.Context, tuner string) (float64, bool)

// CNStatus は C/N を出せるかどうか
type CNStatus string

const (
	// CNOff は C/N を読む先（tuner-signal）が設定されていない
	CNOff CNStatus = "off"
	CNOK  CNStatus = "ok"
	// CNPending は受信を始めたばかりで、まだ読みに行っていない
	CNPending CNStatus = "pending"
	// CNUnavailable は設定されているが、このチューナーの値が読めない
	CNUnavailable CNStatus = "unavailable"
)

// cnStale より古い C/N は出さない
const cnStale = 5 * time.Second

// dropWindow は直近の TEI を数える長さ。受信状況（media.Signal）の窓とそろえる
const dropWindow = media.SignalWindow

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
	Signal Signal `json:"signal"`
	// 受信を始めてからの合計
	Total Total `json:"total"`
	// CN は直近の C/N（dB）。CNStatus が ok のときだけ
	CN       *float64 `json:"cn,omitempty"`
	CNStatus CNStatus `json:"cnStatus"`
}

// Signal は受け取った TS の受信状況に、Mirakurun が捨てたパケットの数を足したもの
type Signal struct {
	media.Signal
	// TEI は Mirakurun が誤りの印（TEI）が付いていて捨てたパケットの数（Errors に含む）
	TEI int64 `json:"tei"`
}

// Total は受信を始めてからの合計。TEI は Signal と同じ
type Total struct {
	media.SignalTotal
	TEI int64 `json:"tei"`
}

// ErrStopped は受信が途中で止まったとき（録画に割り込まれたなど）
var ErrStopped = errors.New("受信が止まりました（録画が優先された可能性があります）")

// ErrNoSignal はチューナーを確保できたのに、選局を待っても放送を受け取れなかったとき。
// 電波をつかめないと Mirakurun は選局をやり直し続けて応答を返さないので、チューナーが空かないときと同じく待ち時間で分かる。
// 放送休止中（停波）か、アンテナの向きや配線に問題がある
var ErrNoSignal = errors.New("電波を受信できませんでした（放送休止中か、アンテナの向きや配線に問題があります）")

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
	cn      float64
	cnAt    time.Time
	// cnTried は C/N を一度でも読みに行ったか
	cnTried bool
	// tunerSeen はチューナーがこのストリームに割り当てられたのを Mirakurun で確かめたか
	tunerSeen bool
}

type Prober struct {
	open  Opener
	usage Usage
	cn    CN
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

// SetUsage は TEI を Mirakurun に聞くようにする。設定しなければ TEI は 0（受け取った TS には TEI の付いたパケットが届かない）
func (p *Prober) SetUsage(u Usage) { p.usage = u }

// SetCN は C/N を読めるようにする（tuner-signal）。設定しなければ C/N は出さない
func (p *Prober) SetCN(c CN) { p.cn = c }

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
	// 選局を待っている間から聞きに行き、チューナーが割り当てられたかを確かめる（失敗したときの理由を分けるため）
	if p.usage != nil {
		go p.sample(ctx, pr)
	}
	body, err := p.open(ctx, pr.channelID)
	if err != nil {
		pr.mu.Lock()
		tunerSeen := pr.tunerSeen
		pr.mu.Unlock()
		// チューナーは確保できていたので、空かなかったのではなく電波をつかめなかった
		if errors.Is(err, media.ErrTunerBusy) && tunerSeen {
			return ErrNoSignal
		}
		return err
	}
	defer body.Close()
	pr.mu.Lock()
	pr.receivingAt = p.now()
	pr.mu.Unlock()
	// 放送は途切れないので、読み終わるのは止められたか受信が止まったとき
	_, _ = io.Copy(io.Discard, pr.meter.Reader(body))
	return ErrStopped
}

// sample は選局を待ち始めてから、Mirakurun が捨てたパケットの数と、受信しているチューナーの C/N を 1 秒ごとに記録する
func (p *Prober) sample(ctx context.Context, pr *probe) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for first := true; ; first = false {
		if !first {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
		u, ok := p.usage(ctx, pr.channelID)
		if !ok {
			continue
		}
		var cn float64
		var cnOK bool
		if p.cn != nil && u.Tuner != "" {
			cn, cnOK = p.cn(ctx, u.Tuner)
		}
		now := p.now()
		pr.mu.Lock()
		pr.tunerSeen = true
		pr.cnTried = true
		if cnOK {
			pr.cn, pr.cnAt = cn, now
		}
		pr.samples = append(pr.samples, dropSample{at: now, drops: u.Drops})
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
	cn, cnAt, cnTried := pr.cn, pr.cnAt, pr.cnTried
	pr.mu.Unlock()
	cnFresh := p.cn != nil && !cnAt.IsZero() && p.now().Sub(cnAt) < cnStale
	s := State{ChannelID: pr.channelID, Status: Tuning, CNStatus: cnStatus(p.cn != nil, cnTried, cnFresh)}
	if s.CNStatus == CNOK {
		s.CN = &cn
	}
	switch {
	case err != nil:
		s.Status, s.Error = Failed, err.Error()
	case !receivingAt.IsZero():
		s.Status = Receiving
	}
	if !receivingAt.IsZero() {
		s.Seconds = p.now().Sub(receivingAt).Seconds()
		s.Signal = Signal{Signal: pr.meter.Signal()}
		s.Total = Total{SignalTotal: pr.meter.Total()}
		if window, total, ok := teiFromSamples(samples, p.now()); ok {
			s.Signal.TEI, s.Total.TEI = window, total
		}
		s.Signal.Packets, s.Signal.Errors = mergeErrors(s.Signal.Packets, s.Signal.Errors, s.Signal.TEI)
		s.Total.Packets, s.Total.Errors = mergeErrors(s.Total.Packets, s.Total.Errors, s.Total.TEI)
	}
	return s
}

// cnStatus は C/N を出せるかどうか。configured は C/N を読む先があるか、tried は測ってみたか、fresh は直近 cnStale 以内に測れたか
func cnStatus(configured, tried, fresh bool) CNStatus {
	switch {
	case !configured:
		return CNOff
	case fresh:
		return CNOK
	case !tried:
		return CNPending
	default:
		return CNUnavailable
	}
}

// mergeErrors は受け取った TS の欠け（連続性カウンタの飛び）と TEI を 1 つのエラーの数にまとめる。
// TEI の付いたパケットは Mirakurun が捨てるので、受け取った TS では欠けとして見える。
// 足すと二重に数えるので、多いほうをエラーの数にし、捨てられたパケットも受信したパケット数に入れる
func mergeErrors(packets, errors, tei int64) (int64, int64) {
	return packets + tei, max(errors, tei)
}
