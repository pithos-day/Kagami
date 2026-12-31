package server

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"
)

// 放送中の番組のサムネイルを取るついでに測った受信状況。
// 測っているのは「局」ではなく「局とそのとき空いていたチューナーの組」なので、チューナーの名前と一緒に覚える。
// 受信は 1〜3 秒だけで、選局した直後の値はばらつくので、一覧に印を出すのは続けて悪かったときだけにする。
// パケットの欠けは数秒おきにまとまって出るので、この短さでは当たり外れが大きい。印には使わず、組ごとの表にだけ出す

const (
	// チャンネルごとに覚えておく直近の件数
	receptionKeep = 3
	// 続けてこの回数だけ悪かったら一覧に印を出し、続けてこの回数だけ良かったら消す。
	// C/N は回ごと（チューナーごと）に 2 dB ほど動くので、境目の近くで出たり消えたりしないようにする
	receptionStreak = 2
	// これより古い結果は出さない（集めるのが止まっている、放送が終わったなど）
	receptionMaxAge = 30 * time.Minute

	// 地デジの 64QAM は C/N が 19 dB 前後を下回ると誤りが出始める（画面の antenna/cnLevel.ts と同じ境目）
	receptionWeakCN = 19.0
	receptionBadCN  = 17.0
)

// receptionSample は 1 回サムネイルを取ったときの受信状況
type receptionSample struct {
	ChannelID int64 `json:"channelId"`
	// At は取り始めた時刻（ミリ秒）
	At int64 `json:"at"`
	// OK は映像を取れたか。false は選局を待っても映像が届かなかったとき
	OK bool `json:"ok"`
	// Tuner は受信したチューナーの名前（Mirakurun の名前）。分からなければ空
	Tuner string `json:"tuner,omitempty"`
	// CN はチューナーの C/N（dB）。読めなければない（tuner-signal がない、ロックしていないなど）
	CN *float64 `json:"cn,omitempty"`
	// Packets と Errors は受け取った TS のパケット数と、欠け・エラーの数
	Packets int64 `json:"packets"`
	Errors  int64 `json:"errors"`
}

type receptionKey struct {
	channelID int64
	tuner     string
}

// 受信状況が悪い理由
const (
	// receptionFailed は映像を受け取れなかった
	receptionFailed = "failed"
	// receptionLowCN は C/N が低い
	receptionLowCN = "cn"
)

// poor は s が悪いときの理由。悪くなければ空
func (s receptionSample) poor() string {
	switch {
	case !s.OK:
		return receptionFailed
	case s.CN != nil && *s.CN < receptionWeakCN:
		return receptionLowCN
	}
	return ""
}

// receptionWarning は受信が続けて悪いチャンネル。放送中の番組の一覧に印を出す
type receptionWarning struct {
	ChannelID int64 `json:"channelId"`
	// Level は bad（受信できない・かなり弱い）か weak（やや弱い）
	Level string `json:"level"`
	// Reason は failed / cn（最後に悪かったときの理由）
	Reason string `json:"reason"`
	// 最後に悪かったときのチューナーと C/N
	Tuner string   `json:"tuner,omitempty"`
	CN    *float64 `json:"cn,omitempty"`
	At    int64    `json:"at"`
}

// receptionMarked は samples（同じチャンネルの受信状況、古い順）を見て、一覧に印を出すかを決め直す。
// 直近 receptionStreak 回が続けて悪ければ出し、続けて良ければ消し、どちらでもなければ marked（いまの状態）のまま
func receptionMarked(samples []receptionSample, marked bool) bool {
	if len(samples) < receptionStreak {
		return marked
	}
	poor := 0
	for _, s := range samples[len(samples)-receptionStreak:] {
		if s.poor() != "" {
			poor++
		}
	}
	switch poor {
	case receptionStreak:
		return true
	case 0:
		return false
	}
	return marked
}

// receptionWarningOf は印を出しているチャンネルの samples から、印の中身を作る（最後に悪かったときの値）。
// 悪かった結果が残っていなければ false
func receptionWarningOf(samples []receptionSample) (receptionWarning, bool) {
	for i := len(samples) - 1; i >= 0; i-- {
		s := samples[i]
		reason := s.poor()
		if reason == "" {
			continue
		}
		w := receptionWarning{ChannelID: s.ChannelID, Level: "weak", Reason: reason, Tuner: s.Tuner, CN: s.CN, At: s.At}
		if !s.OK || (s.CN != nil && *s.CN < receptionBadCN) {
			w.Level = "bad"
		}
		return w, true
	}
	return receptionWarning{}, false
}

// receptionLog は受信状況の記録
type receptionLog struct {
	mu sync.Mutex
	// チャンネル ID → 直近の受信状況（古い順、receptionKeep 件まで）。続けて悪いときに一覧へ印を出す
	recent map[int64][]receptionSample
	// 一覧に印を出しているチャンネル（receptionMarked）
	marked map[int64]bool
	// チャンネルとチューナーの組 → 最後の受信状況。どのチューナーが悪いかを管理者に見せる
	byTuner map[receptionKey]receptionSample
}

func newReceptionLog() *receptionLog {
	return &receptionLog{
		recent:  map[int64][]receptionSample{},
		marked:  map[int64]bool{},
		byTuner: map[receptionKey]receptionSample{},
	}
}

func (l *receptionLog) clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	clear(l.recent)
	clear(l.marked)
	clear(l.byTuner)
}

// record は 1 回分の受信状況を覚える。
// チューナーが割り当てられる前に失敗したもの（Mirakurun のエラーなど）は、受信の良し悪しではないので覚えない
func (l *receptionLog) record(s receptionSample) {
	if s.Tuner == "" && !s.OK {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := append(l.recent[s.ChannelID], s)
	if len(recent) > receptionKeep {
		recent = recent[len(recent)-receptionKeep:]
	}
	l.recent[s.ChannelID] = recent
	if receptionMarked(recent, l.marked[s.ChannelID]) {
		l.marked[s.ChannelID] = true
	} else {
		delete(l.marked, s.ChannelID)
	}
	if s.Tuner != "" {
		l.byTuner[receptionKey{s.ChannelID, s.Tuner}] = s
	}
}

// forget は keep が false を返したチャンネルの受信状況を捨てる（放送が終わったチャンネル）
func (l *receptionLog) forget(keep func(channelID int64) bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id := range l.recent {
		if !keep(id) {
			delete(l.recent, id)
			delete(l.marked, id)
		}
	}
	for key := range l.byTuner {
		if !keep(key.channelID) {
			delete(l.byTuner, key)
		}
	}
}

// warnings は受信が続けて悪いチャンネル（チャンネル ID の順）
func (l *receptionLog) warnings(now time.Time) []receptionWarning {
	l.mu.Lock()
	defer l.mu.Unlock()
	res := []receptionWarning{}
	for id := range l.marked {
		w, ok := receptionWarningOf(l.recent[id])
		if ok && now.Sub(time.UnixMilli(w.At)) < receptionMaxAge {
			res = append(res, w)
		}
	}
	slices.SortFunc(res, func(a, b receptionWarning) int { return cmp.Compare(a.ChannelID, b.ChannelID) })
	return res
}

// samples はチャンネルとチューナーの組ごとの最後の受信状況（チャンネル ID、チューナーの名前の順）
func (l *receptionLog) samples(now time.Time) []receptionSample {
	l.mu.Lock()
	defer l.mu.Unlock()
	res := []receptionSample{}
	for key, s := range l.byTuner {
		if now.Sub(time.UnixMilli(s.At)) >= receptionMaxAge {
			delete(l.byTuner, key)
			continue
		}
		res = append(res, s)
	}
	slices.SortFunc(res, func(a, b receptionSample) int {
		return cmp.Or(cmp.Compare(a.ChannelID, b.ChannelID), cmp.Compare(a.Tuner, b.Tuner))
	})
	return res
}

// receptionFromHeader は transcoder がサムネイルと一緒に返した受信状況を読む（api.SnapshotTunerHeader など）
func receptionFromHeader(h http.Header) receptionSample {
	var s receptionSample
	if tuner, err := url.QueryUnescape(h.Get("X-Kagami-Tuner")); err == nil {
		s.Tuner = tuner
	}
	if v := h.Get("X-Kagami-CN"); v != "" {
		if cn, err := strconv.ParseFloat(v, 64); err == nil {
			s.CN = &cn
		}
	}
	s.Packets, _ = strconv.ParseInt(h.Get("X-Kagami-Packets"), 10, 64)
	s.Errors, _ = strconv.ParseInt(h.Get("X-Kagami-Errors"), 10, 64)
	return s
}
