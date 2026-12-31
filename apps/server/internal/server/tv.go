package server

// テレビにつないだ端末（ラズパイの Chromium など）で開く視聴用ページと、スマホからの操作。
//
//   - 登録: TV の画面に出したコードを管理者が入力すると、TV に TV 用のトークン（Cookie）を渡す
//   - 操作: スマホが POST /api/kagami/tvs/{id}/control で電源・チャンネル・音量などを変える
//   - 中継: TV とスマホは SSE で TV の状態を受け取り、変わるたびに全体を送り直す
//   - 再生: TV は電源を入れた人（操作した人）として再生する。視聴履歴と視聴中の表示はその人に付く。
//     TV のトークンで使えるのは視聴に要る API だけで、権限は一般ユーザーに落とす
//   - 録画: スマホの録画のページから、ライブの代わりに録画を流せる。ライブに戻すときはリモコンでチャンネルを選ぶ

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

const (
	tvCookieName = "kagami_tv"
	// TV は置きっぱなしなので、登録し直さなくて済むよう長くする（消すときは管理者が登録を消す）
	tvCookieTTL = 10 * 365 * 24 * time.Hour
	// 登録用のコードの有効期間と、同時に出せる数（全体と、1 台の端末から）
	tvPairingTTL          = 10 * time.Minute
	maxTVPairing          = 128
	maxTVPairingPerClient = 8
	// SSE の接続を保つために送る空のイベントの間隔
	tvKeepAlive = 25 * time.Second
	// 録画中のチャンネルへ移すかを決めるときの、チューナーと録画の問い合わせの時間切れ
	tvFallbackTimeout = 10 * time.Second
	// 視聴用ページとの接続が切れてからオフにするまでの時間。server の再起動（デプロイ）では切らない長さにする。
	// 端末の電源を抜いたままにしても、次に起動したときに勝手に再生を始めないようにする
	defaultTVOfflineGrace = 90 * time.Second
)

// 視聴用ページが報告する再生の状態
const (
	tvStarting = "starting"
	tvPlaying  = "playing"
	// tvStalled は再生を始めたあとで、映像が進まなくなっている
	tvStalled = "stalled"
	tvError   = "error"
	// tvEnded は録画を終わりまで流した
	tvEnded = "ended"
)

var errTVOffline = errors.New("TV がつながっていません。TV の電源と、視聴用ページが開いているかを確かめてください")

// errTVPowerOff は、オフの TV に、つけていないとできない操作をしたとき
var errTVPowerOff = errors.New("TV がオフです。先に TV をつけてください")

// tvPlayback は視聴用ページが報告した再生の状態
type tvPlayback struct {
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	ChannelID int64  `json:"channelId"`
	// RecordedID は流している録画（ライブなら 0）
	RecordedID int64 `json:"recordedId,omitempty"`
	// Quality はライブを流している画質。手元の画面は同じ画質で開き、transcoder の同じ変換を見る
	Quality string `json:"quality,omitempty"`
	// Audio はライブを流している音声（main か sub）。画質と同じく、手元の画面が同じ変換を開くのに使う
	Audio string `json:"audio,omitempty"`
	// Signal はチューナーの受信状況（直近 10 秒）。リモコンにアンテナの本数で出す
	Signal *tvSignal `json:"signal,omitempty"`
	// Datacast はデータ放送の状態。リモコンのデータ放送のボタンを押せるかを決める
	Datacast *tvDatacast `json:"datacast,omitempty"`
	// Transport は再生位置と一時停止。リモコンの再生バーに出す（ライブも録画も放送時刻で表す）
	Transport *tvTransport `json:"transport,omitempty"`
}

// tvTransport は視聴用ページの再生位置。時刻はどれも放送時刻（Unix ミリ秒）
type tvTransport struct {
	// Wall はいま映っている場面の放送時刻
	Wall   int64 `json:"wall"`
	Paused bool  `json:"paused,omitempty"`
	// AtLive はライブの最新を再生しているか（ライブだけ）
	AtLive bool `json:"atLive,omitempty"`
	// From〜To は再生バーの範囲、Ranges はその中で再生できる区間
	From   int64      `json:"from"`
	To     int64      `json:"to"`
	Ranges [][2]int64 `json:"ranges,omitempty"`
	// Age は Wall を読んでからのミリ秒。TV は報告するまでの時間を入れ、server は受け取ってから送るまでの時間を足す。
	// リモコンは時計を合わせずに、これで今の位置を見積もる（位置を読み直さずに送り直した報告でも、古さが分かる）
	Age int64 `json:"age"`
	// At は Wall を読んだときの server の時計（Unix ミリ秒。TV が server の時計とのずれを足して入れる）。
	// 手元の画面はこれで TV と同じ場面を流す。ずれが分からないうちはない
	At int64 `json:"at,omitempty"`
}

// 再生バーの区間の数の上限（報告の大きさを抑える）
const maxTransportRanges = 32

func (t *tvTransport) valid() bool {
	if t == nil {
		return true
	}
	if t.Wall < 0 || t.From < 0 || t.To < t.From || t.Age < 0 || t.At < 0 || len(t.Ranges) > maxTransportRanges {
		return false
	}
	for _, r := range t.Ranges {
		if r[1] < r[0] {
			return false
		}
	}
	return true
}

type tvSignal struct {
	Packets     int64   `json:"packets"`
	Errors      int64   `json:"errors"`
	IdleSeconds float64 `json:"idleSeconds"`
}

type tvDatacast struct {
	// DisabledReason はデータ放送を出せない理由（データ放送のない番組など）
	DisabledReason string `json:"disabledReason,omitempty"`
	// Open は出しているか。Loaded は文書を開いたか、Visible は文書が見えているか
	Open    bool `json:"open,omitempty"`
	Loaded  bool `json:"loaded,omitempty"`
	Visible bool `json:"visible,omitempty"`
	// UsedKeys は文書が使うキーのグループ（basic、data-button など）
	UsedKeys []string `json:"usedKeys,omitempty"`
}

// データ放送のキー（STD-B24 のキー番号。十字・数字・決定・戻る・d・4 色）
const (
	minDatacastKey = 1
	maxDatacastKey = 24
)

func (p tvPlayback) valid() bool {
	switch p.Status {
	case tvStarting, tvPlaying, tvStalled, tvError, tvEnded:
	default:
		return false
	}
	if p.ChannelID < 0 || p.RecordedID < 0 || !p.Transport.valid() {
		return false
	}
	if len(p.Error) > 1024 || len(p.Quality) > store.MaxTVQualityLen {
		return false
	}
	if p.Audio != "" && !validTVAudio(p.Audio) {
		return false
	}
	if s := p.Signal; s != nil && (s.Packets < 0 || s.Errors < 0 || s.IdleSeconds < 0) {
		return false
	}
	if d := p.Datacast; d != nil {
		if len(d.DisabledReason) > 256 || len(d.UsedKeys) > 8 {
			return false
		}
		for _, k := range d.UsedKeys {
			if len(k) > 32 {
				return false
			}
		}
	}
	return true
}

// tvMainAudio は主音声。store では空にする
const tvMainAudio = "main"

func validTVAudio(audio string) bool { return audio == tvMainAudio || audio == store.TVSubAudio }

// tvKey はリモコンで押したデータ放送のキー。Seq は押すたびに増え、視聴用ページは増えたときだけ押す
type tvKey struct {
	Seq int64 `json:"seq"`
	Key int   `json:"key"`
}

// 再生の操作（tvCommand の Action）
const (
	tvSeek  = "seek"
	tvPause = "pause"
	tvPlay  = "play"
	// tvLive はライブの最新へ戻る
	tvLive = "live"
)

// tvCommand はリモコンからの再生の操作。Seq は操作するたびに増え、視聴用ページは増えたときだけ動かす
type tvCommand struct {
	Seq    int64  `json:"seq"`
	Action string `json:"action"`
	// Wall は seek の行き先の放送時刻（Unix ミリ秒）
	Wall int64 `json:"wall,omitempty"`
}

// tvView は TV の状態。スマホと TV の両方に同じものを送る
type tvView struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Connected bool             `json:"connected"`
	Power     bool             `json:"power"`
	ChannelID int64            `json:"channelId,omitempty"`
	Operator  *person          `json:"operator,omitempty"`
	Settings  store.TVSettings `json:"settings"`
	// Preferences は TV の外観設定（保存した項目だけ。キーと値はユーザーの表示の設定と同じ）
	Preferences map[string]string `json:"preferences"`
	Playback    *tvPlayback       `json:"playback,omitempty"`
	// Notice は TV が自分で動いたときの知らせ（録画中のチャンネルへ移したなど）。次に操作すると消える
	Notice string `json:"notice,omitempty"`
	// DatacastOpen はリモコンでデータ放送を出すようにしたか（オフにすると戻す）
	DatacastOpen bool `json:"datacastOpen,omitempty"`
	// DatacastKey はリモコンで最後に押したデータ放送のキー
	DatacastKey *tvKey `json:"datacastKey,omitempty"`
	// Command はリモコンで最後にした再生の操作（シーク・一時停止・再生・ライブへ戻る）
	Command *tvCommand `json:"command,omitempty"`
	// Agent は端末で動く kagami-tv（Chromium の起動と CEC を受け持つ）がつながっているか。
	// Connected は視聴用ページのほうで、操作できるかはそちらで決める
	Agent *tvAgentView `json:"agent,omitempty"`
	// Recorded は流している録画（ライブのときはない）
	Recorded *tvRecordedView `json:"recorded,omitempty"`
}

// tvRecordedView は TV で流している録画と、TV が再生に使う記録
type tvRecordedView struct {
	store.TVRecorded
	// Position は操作した人がどこまで見たか（秒）。TV はここから再生を始める
	Position float64 `json:"position"`
	// Archive は保存用のエンコードの記録（字幕・途切れた区間・ファイルの先頭の放送時刻）。なければない
	Archive *tvArchiveView `json:"archive,omitempty"`
}

// tvArchiveView は store.Archive のうち、TV が録画の再生に使うもの（web の RecordedArchive と同じ名前）
type tvArchiveView struct {
	State              store.ArchiveState `json:"state"`
	TSVideoFileID      int64              `json:"tsVideoFileId"`
	EncodedVideoFileID int64              `json:"encodedVideoFileId,omitempty"`
	Captions           bool               `json:"captions,omitempty"`
	SubAudio           bool               `json:"subAudio,omitempty"`
	TSStartAt          int64              `json:"tsStartAt,omitempty"`
	EncodedStartAt     int64              `json:"encodedStartAt,omitempty"`
	Gaps               [][2]float64       `json:"gaps,omitempty"`
}

type tvAgentView struct {
	// Outdated は server が配っているものと違うバイナリで動いている（更新を待っている）
	Outdated bool `json:"outdated,omitempty"`
}

type tvPairing struct {
	code    string
	expires time.Time
	// client はコードを出した端末（clientIP）
	client string
	// 管理者が登録したら、TV が次に聞きに来たときに渡すトークン
	token string
	// claimed は管理者が登録し始めた（同じコードで TV を 2 つ作らないよう、TV を作る前に立てる）
	claimed bool
}

// tvLiveState は TV ごとに、メモリだけに持つ状態
type tvLiveState struct {
	// conns は視聴用ページの接続の数
	conns int
	// playback は報告された再生の状態（ページがつながっているあいだだけ）、reportedAt はそれを受け取った時刻
	playback   *tvPlayback
	reportedAt time.Time
	notice     string
	// datacast はデータ放送を出すようにしたか、key は最後に押したデータ放送のキー
	datacast bool
	key      *tvKey
	// command は最後にした再生の操作
	command *tvCommand
	// offline は接続が切れた TV をオフにするタイマー（つなぎ直したら止める）
	offline *time.Timer
}

// tvHub は登録中のコード、TV ごとの接続と報告された再生の状態（メモリだけに持つもの）と、変わったことの知らせ
type tvHub struct {
	mu       sync.Mutex
	pairings map[string]*tvPairing
	states   map[string]*tvLiveState
	// keySeq はデータ放送のキーと再生の操作の番号。server を起動し直しても前より大きくなるよう、起動した時刻から数える
	keySeq int64
	subs   map[chan struct{}]struct{}
	// agents は TV ごとの kagami-tv の接続と、名乗ったバイナリの SHA-256
	agents map[string]map[chan struct{}]string
	// onOffline は猶予を過ぎても接続がない TV で呼ぶ（Server が設定する）
	onOffline func(tvID string)
	grace     time.Duration
}

func (h *tvHub) init() {
	h.pairings = map[string]*tvPairing{}
	h.states = map[string]*tvLiveState{}
	h.keySeq = time.Now().UnixMilli()
	h.subs = map[chan struct{}]struct{}{}
	h.agents = map[string]map[chan struct{}]string{}
}

// stateLocked は TV の状態。なければ作る。h.mu を持って呼ぶ
func (h *tvHub) stateLocked(tvID string) *tvLiveState {
	s := h.states[tvID]
	if s == nil {
		s = &tvLiveState{}
		h.states[tvID] = s
	}
	return s
}

func (h *tvHub) subscribeAgent(tvID, sha string) chan struct{} {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	if h.agents[tvID] == nil {
		h.agents[tvID] = map[chan struct{}]string{}
	}
	h.agents[tvID][ch] = sha
	h.mu.Unlock()
	h.changed()
	return ch
}

func (h *tvHub) unsubscribeAgent(ch chan struct{}, tvID string) {
	h.mu.Lock()
	delete(h.subs, ch)
	delete(h.agents[tvID], ch)
	if len(h.agents[tvID]) == 0 {
		delete(h.agents, tvID)
	}
	h.mu.Unlock()
	h.changed()
}

// agentSHA は TV の kagami-tv が名乗った SHA-256。つながっていなければ false
func (h *tvHub) agentSHA(tvID string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, sha := range h.agents[tvID] {
		return sha, true
	}
	return "", false
}

// watchOfflineLocked は、猶予のあいだに TV がつながらなければ onOffline を呼ぶ。h.mu を持って呼ぶ
func (h *tvHub) watchOfflineLocked(tvID string) {
	s := h.stateLocked(tvID)
	if h.onOffline == nil || s.offline != nil || s.conns > 0 {
		return
	}
	s.offline = time.AfterFunc(h.grace, func() {
		h.mu.Lock()
		stillOffline := s.offline != nil && s.conns == 0
		s.offline = nil
		h.mu.Unlock()
		if stillOffline {
			h.onOffline(tvID)
		}
	})
}

// stopTimers は待っているタイマーを全部止める（テストの終わり）
func (h *tvHub) stopTimers() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.states {
		if s.offline != nil {
			s.offline.Stop()
			s.offline = nil
		}
	}
}

// changed は SSE で待っている全員に、状態を送り直すよう知らせる
func (h *tvHub) changed() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (h *tvHub) subscribe(tvID string) chan struct{} {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	if tvID != "" {
		s := h.stateLocked(tvID)
		s.conns++
		if s.offline != nil {
			s.offline.Stop()
			s.offline = nil
		}
	}
	h.mu.Unlock()
	if tvID != "" {
		h.changed()
	}
	return ch
}

func (h *tvHub) unsubscribe(ch chan struct{}, tvID string) {
	h.mu.Lock()
	delete(h.subs, ch)
	if tvID != "" {
		s := h.stateLocked(tvID)
		s.conns--
		if s.conns <= 0 {
			s.conns = 0
			s.playback = nil
			h.watchOfflineLocked(tvID)
		}
	}
	h.mu.Unlock()
	if tvID != "" {
		h.changed()
	}
}

func (h *tvHub) connected(tvID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.states[tvID]
	return s != nil && s.conns > 0
}

// setPlayback は報告を覚え、前の報告から失敗に変わったら true を返す（受信状況だけの報告では動かない）
func (h *tvHub) setPlayback(tvID string, p tvPlayback) bool {
	h.mu.Lock()
	s := h.stateLocked(tvID)
	prev := s.playback
	s.playback, s.reportedAt = &p, time.Now()
	h.mu.Unlock()
	h.changed()
	return p.Status == tvError && (prev == nil || prev.Status != tvError || prev.ChannelID != p.ChannelID)
}

func (h *tvHub) setDatacast(tvID string, open bool) {
	h.mu.Lock()
	h.stateLocked(tvID).datacast = open
	h.mu.Unlock()
}

func (h *tvHub) pressKey(tvID string, key int) {
	h.mu.Lock()
	h.keySeq++
	h.stateLocked(tvID).key = &tvKey{Seq: h.keySeq, Key: key}
	h.mu.Unlock()
}

func (h *tvHub) command(tvID, action string, wall int64) {
	h.mu.Lock()
	h.keySeq++
	h.stateLocked(tvID).command = &tvCommand{Seq: h.keySeq, Action: action, Wall: wall}
	h.mu.Unlock()
}

func (h *tvHub) setNotice(tvID, notice string) {
	h.mu.Lock()
	h.stateLocked(tvID).notice = notice
	h.mu.Unlock()
}

// newPairing は client の TV の画面に出す 6 桁のコードを作る。
// ログインしていなくても呼べるので、1 台で枠を埋められないよう、同じ端末から出しすぎたら古いものを取り消す
func (h *tvHub) newPairing(client string, now time.Time) (string, *tvPairing, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var waiting []string
	for id, p := range h.pairings {
		switch {
		case now.After(p.expires):
			delete(h.pairings, id)
		case p.client == client && !p.claimed:
			waiting = append(waiting, id)
		}
	}
	if len(waiting) >= maxTVPairingPerClient {
		delete(h.pairings, slices.MinFunc(waiting, func(a, b string) int {
			return h.pairings[a].expires.Compare(h.pairings[b].expires)
		}))
	}
	if len(h.pairings) >= maxTVPairing {
		return "", nil, errors.New("登録の待ちが多すぎます。しばらくしてからやり直してください")
	}
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
		if err != nil {
			return "", nil, err
		}
		code := fmt.Sprintf("%06d", n.Int64())
		if h.findPairingLocked(code, now) != nil {
			continue
		}
		p := &tvPairing{code: code, client: client, expires: now.Add(tvPairingTTL)}
		id := newSecret()
		h.pairings[id] = p
		return id, p, nil
	}
}

func (h *tvHub) findPairingLocked(code string, now time.Time) *tvPairing {
	for _, p := range h.pairings {
		if p.code == code && now.Before(p.expires) && !p.claimed {
			return p
		}
	}
	return nil
}

// claimPairing は code の登録待ちを、この登録のものとして押さえる。同時に同じコードで登録しても、押さえられるのは 1 つだけ。
// 押さえたら期限を延ばし、TV を作っている間や、TV がトークンを取りに来る前に期限が切れないようにする
func (h *tvHub) claimPairing(code string, now time.Time) *tvPairing {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.findPairingLocked(code, now)
	if p != nil {
		p.claimed = true
		p.expires = now.Add(tvPairingTTL)
	}
	return p
}

func newSecret() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}

// startTVs は TV の中継を始める。オンのまま止まっていた TV も、猶予のあいだにつながらなければオフにする
func (srv *Server) startTVs() {
	srv.tvs.init()
	srv.tvs.grace = srv.cfg.TVOfflineGrace
	if srv.tvs.grace <= 0 {
		srv.tvs.grace = defaultTVOfflineGrace
	}
	srv.tvs.onOffline = srv.turnOffDisconnectedTV
	srv.tvs.mu.Lock()
	for _, tv := range srv.store.TVs() {
		if tv.Power {
			srv.tvs.watchOfflineLocked(tv.ID)
		}
	}
	srv.tvs.mu.Unlock()
}

func (srv *Server) turnOffDisconnectedTV(tvID string) {
	if err := srv.turnOffTV(tvID, "視聴用ページがつながらない"); err != nil {
		srv.cfg.Logger.Warn("つながらない TV をオフにできません", "err", err)
	}
}

// turnOffTV は、スマホからの操作ではなく reason のために TV をオフにする。オフなら何もしない
func (srv *Server) turnOffTV(tvID, reason string) error {
	tv, ok := srv.store.TV(tvID)
	if !ok || !tv.Power {
		return nil
	}
	if err := srv.store.SetTVState(tvID, store.TVState{}); err != nil {
		return err
	}
	srv.cfg.Logger.Info("TV をオフにしました", "tv", tv.Name, "reason", reason)
	srv.tvs.setNotice(tvID, "")
	srv.tvs.setDatacast(tvID, false)
	srv.tvs.changed()
	return nil
}

// ---- 登録 ----

// startTVPairing は視聴用ページが最初に呼ぶ。画面に出すコードと、登録されたかを聞くための ID を返す
func (srv *Server) startTVPairing(w http.ResponseWriter, r *http.Request) {
	id, p, err := srv.tvs.newPairing(clientIP(r), time.Now())
	if err != nil {
		writeError(w, http.StatusTooManyRequests, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "code": p.code, "expiresAt": p.expires.UnixMilli()})
}

// pollTVPairing は登録されたかを返す。登録されていれば TV 用のトークンを Cookie にして渡す
func (srv *Server) pollTVPairing(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	srv.tvs.mu.Lock()
	p, ok := srv.tvs.pairings[id]
	if ok && time.Now().After(p.expires) {
		delete(srv.tvs.pairings, id)
		ok = false
	}
	var token string
	if ok && p.token != "" {
		token = p.token
		delete(srv.tvs.pairings, id)
	}
	srv.tvs.mu.Unlock()
	switch {
	case !ok:
		writeJSON(w, http.StatusNotFound, map[string]string{"status": "expired", "error": "コードの期限が切れました"})
	case token == "":
		writeJSON(w, http.StatusOK, map[string]string{"status": "pending"})
	default:
		http.SetCookie(w, &http.Cookie{
			Name:     tvCookieName,
			Value:    token,
			Path:     "/",
			MaxAge:   int(tvCookieTTL.Seconds()),
			HttpOnly: true,
			Secure:   isHTTPS(r),
			SameSite: http.SameSiteLaxMode,
		})
		writeJSON(w, http.StatusOK, map[string]string{"status": "approved"})
	}
}

// registerTV は TV の画面に出ているコードで TV を登録する（管理者だけ）
func (srv *Server) registerTV(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	code := strings.TrimSpace(body.Code)
	p := srv.tvs.claimPairing(code, time.Now())
	if p == nil {
		writeError(w, http.StatusNotFound, "コードが見つかりません。TV の画面に出ている 6 桁の数字を入れてください（10 分で変わります）")
		return
	}
	tv, token, err := srv.store.CreateTV(strings.TrimSpace(body.Name))
	if err != nil {
		// 作れなかったら、同じコードでやり直せるように放す
		srv.tvs.mu.Lock()
		p.claimed = false
		srv.tvs.mu.Unlock()
		writeStoreError(w, err)
		return
	}
	srv.tvs.mu.Lock()
	p.token = token
	srv.tvs.mu.Unlock()
	srv.tvs.changed()
	writeJSON(w, http.StatusCreated, srv.tvView(tv))
}

func (srv *Server) renameTV(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := srv.store.RenameTV(r.PathValue("id"), strings.TrimSpace(body.Name)); err != nil {
		writeStoreError(w, err)
		return
	}
	srv.tvs.changed()
	w.WriteHeader(http.StatusNoContent)
}

// putTVPreference は TV の外観設定を 1 項目だけ保存する。リモコンを使える人ならだれでも変えられる（音量と同じ）
func (srv *Server) putTVPreference(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Value string `json:"value"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	srv.writeTVPreferenceResult(w, srv.store.SetTVPreference(r.PathValue("id"), r.PathValue("key"), body.Value))
}

// deleteTVPreference は TV の外観設定の 1 項目を既定に戻す
func (srv *Server) deleteTVPreference(w http.ResponseWriter, r *http.Request) {
	srv.writeTVPreferenceResult(w, srv.store.DeleteTVPreference(r.PathValue("id"), r.PathValue("key")))
}

func (srv *Server) writeTVPreferenceResult(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrInvalidPreference):
		writeError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		writeStoreError(w, err)
	default:
		srv.tvs.changed()
		w.WriteHeader(http.StatusNoContent)
	}
}

func (srv *Server) deleteTV(w http.ResponseWriter, r *http.Request) {
	if err := srv.store.DeleteTV(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	// TV の SSE は次の知らせで登録が消えたことに気づいて切れる
	srv.tvs.changed()
	w.WriteHeader(http.StatusNoContent)
}

// ---- 状態 ----

func (srv *Server) tvView(tv store.TV) tvView {
	v := tvView{
		ID: tv.ID, Name: tv.Name, Connected: srv.tvs.connected(tv.ID),
		Power: tv.Power, ChannelID: tv.ChannelID, Settings: tv.Settings,
		Preferences: maps.Clone(tv.Preferences),
	}
	if v.Preferences == nil {
		v.Preferences = map[string]string{}
	}
	if u, ok := srv.store.User(tv.OperatorID); ok && tv.Power {
		v.Operator = &person{ID: u.ID, DisplayName: u.Shown(), AvatarVersion: avatarVersion(u)}
	}
	srv.tvs.mu.Lock()
	if s := srv.tvs.states[tv.ID]; s != nil {
		if s.playback != nil && tv.Power {
			// 覚えている報告は書き換えず、送るたびに報告からの時間を入れる
			p := *s.playback
			if p.Transport != nil {
				t := *p.Transport
				t.Age += time.Since(s.reportedAt).Milliseconds()
				p.Transport = &t
			}
			v.Playback = &p
		}
		v.Notice = s.notice
		if tv.Power {
			v.DatacastOpen = s.datacast
			if s.key != nil {
				k := *s.key
				v.DatacastKey = &k
			}
			if s.command != nil {
				c := *s.command
				v.Command = &c
			}
		}
	}
	srv.tvs.mu.Unlock()
	if r := tv.Recorded; r != nil && tv.Power {
		v.Recorded = &tvRecordedView{TVRecorded: *r, Position: srv.store.Progress(tv.OperatorID, r.ID)}
		if a, ok := srv.store.Archive(r.ID); ok {
			v.Recorded.Archive = &tvArchiveView{
				State: a.State, TSVideoFileID: a.TSVideoFileID, EncodedVideoFileID: a.EncodedVideoFileID,
				Captions: a.Captions, SubAudio: a.SubAudio, TSStartAt: a.TSStartAt, EncodedStartAt: a.EncodedStartAt, Gaps: a.Gaps,
			}
		}
	}
	if sha, ok := srv.tvs.agentSHA(tv.ID); ok {
		v.Agent = &tvAgentView{Outdated: !srv.agents.current(sha)}
	}
	return v
}

func (srv *Server) tvViews() []tvView {
	tvs := srv.store.TVs()
	out := make([]tvView, len(tvs))
	for i, tv := range tvs {
		out[i] = srv.tvView(tv)
	}
	return out
}

func (srv *Server) listTVs(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, srv.tvViews())
}

// tvEvents はスマホ向け。TV の一覧と状態を、変わるたびに送る。
// つないだままログアウトしたり、ユーザーが消されたりしたら、そこで終える
func (srv *Server) tvEvents(w http.ResponseWriter, r *http.Request) {
	srv.serveTVEvents(w, r, srv.tvs.attach(""), func() (any, bool) {
		if _, ok := srv.currentUser(r); !ok {
			return nil, false
		}
		return srv.tvViews(), true
	})
}

// selfTV は視聴用ページ向け。登録されていれば自分の状態を返す
func (srv *Server) selfTV(w http.ResponseWriter, r *http.Request) {
	tv, ok := srv.currentTV(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "この TV は登録されていません")
		return
	}
	writeJSON(w, http.StatusOK, srv.tvView(tv))
}

// selfTVEvents は視聴用ページ向け。自分の状態を、変わるたびに送る。つないでいるあいだは「つながっている」と数える
func (srv *Server) selfTVEvents(w http.ResponseWriter, r *http.Request) {
	tv, ok := srv.currentTV(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "この TV は登録されていません")
		return
	}
	srv.serveTVEvents(w, r, srv.tvs.attach(tv.ID), srv.selfSnapshot(tv.ID))
}

func (srv *Server) selfSnapshot(tvID string) func() (any, bool) {
	return func() (any, bool) {
		latest, ok := srv.store.TV(tvID)
		if !ok {
			return nil, false
		}
		return srv.tvView(latest), true
	}
}

// attach は視聴用ページ（tvID が空ならスマホ）の SSE の接続を数える
func (h *tvHub) attach(tvID string) func() (chan struct{}, func()) {
	return func() (chan struct{}, func()) {
		ch := h.subscribe(tvID)
		return ch, func() { h.unsubscribe(ch, tvID) }
	}
}

// serveTVEvents は snapshot を SSE で送り、変わるたびに送り直す。snapshot が false を返したら終える
func (srv *Server) serveTVEvents(w http.ResponseWriter, r *http.Request, attach func() (chan struct{}, func()), snapshot func() (any, bool)) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)

	ch, detach := attach()
	defer detach()
	ticker := time.NewTicker(tvKeepAlive)
	defer ticker.Stop()

	send := func() bool {
		v, ok := snapshot()
		if !ok {
			return false
		}
		b, err := json.Marshal(v)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send() {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			if !send() {
				return
			}
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}

// reportTV は視聴用ページが再生の状態を知らせる。録画にチューナーを取られて止まったら、録画中のチャンネルへ移す
func (srv *Server) reportTV(w http.ResponseWriter, r *http.Request) {
	tv, ok := srv.currentTV(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "この TV は登録されていません")
		return
	}
	var p tvPlayback
	if !readJSON(w, r, &p) {
		return
	}
	if !p.valid() {
		writeError(w, http.StatusBadRequest, "再生の状態が正しくありません")
		return
	}
	// 録画が見られなかったときは、録画中のチャンネルへは移さない（チューナーの空きとは関係ない）
	if srv.tvs.setPlayback(tv.ID, p) && tv.Power && tv.Recorded == nil && p.RecordedID == 0 &&
		p.ChannelID > 0 && p.ChannelID == tv.ChannelID {
		srv.background.Add(1)
		go func() {
			defer srv.background.Done()
			srv.tvFallback(tv.ID, p.ChannelID)
		}()
	}
	w.WriteHeader(http.StatusNoContent)
}

// tvFallback はチューナーに空きがないために見られなかったとき、録画中のチャンネルへ移す
// （録画しているチャンネルはチューナーを増やさずに見られる）。いまのチャンネルを録画しているなら動かさない
func (srv *Server) tvFallback(tvID string, failed int64) {
	ctx, cancel := context.WithTimeout(context.Background(), tvFallbackTimeout)
	defer cancel()
	var tuners struct {
		Free     int     `json:"free"`
		Channels []int64 `json:"channels"`
	}
	// そのチャンネルを受信できるチューナーに空きがあるか、見られなかったチャンネルをまだ受信している（一時的な失敗）なら、
	// 移らずに開き直させる。地上波のチューナーが空いていても BS は見られないので、放送波ごとに数えてもらう
	u := srv.cfg.TranscoderURL.JoinPath("/api/play/tuners")
	u.RawQuery = "channelId=" + strconv.FormatInt(failed, 10)
	if err := srv.getJSON(ctx, u, &tuners); err != nil ||
		tuners.Free > 0 || slices.Contains(tuners.Channels, failed) {
		return
	}
	recs, err := srv.recordings(ctx)
	if err != nil {
		return
	}
	target := fallbackChannel(recs, failed)
	if target == 0 {
		return
	}
	tv, ok := srv.store.TV(tvID)
	// 待っているあいだにチャンネルを変えられたか、録画に切り替えられていたら、そちらを優先する
	if !ok || !tv.Power || tv.Recorded != nil || tv.ChannelID != failed {
		return
	}
	if err := srv.store.SetTVState(tvID, store.TVState{Power: true, ChannelID: target, OperatorID: tv.OperatorID}); err != nil {
		srv.cfg.Logger.Warn("TV のチャンネルを変えられません", "err", err)
		return
	}
	srv.tvs.setNotice(tvID, "チューナーに空きがないため、録画中のチャンネルに切り替えました")
	srv.tvs.changed()
}

// fallbackChannel は移る先の録画中のチャンネル。見られなかったチャンネルを録画しているなら 0（移っても同じ）
func fallbackChannel(recs []recordingItem, failed int64) int64 {
	for _, rec := range recs {
		if rec.ChannelID == failed {
			return 0
		}
	}
	for _, rec := range recs {
		if rec.ChannelID > 0 {
			return rec.ChannelID
		}
	}
	return 0
}

// ---- 操作 ----

// tvControl はスマホからの操作。指定した項目だけを変える
type tvControl struct {
	Power     *bool  `json:"power"`
	ChannelID *int64 `json:"channelId"`
	Volume    *int   `json:"volume"`
	Muted     *bool  `json:"muted"`
	Captions  *bool  `json:"captions"`
	Comments  *bool  `json:"comments"`
	// Audio は聞く音声（main か sub）。いま流しているものに対して選ぶ
	Audio *string `json:"audio"`
	// Quality は変換して流すときの画質の名前。空なら既定の画質に戻す
	Quality *string `json:"quality"`
	// Datacast はデータ放送を出すか。DatacastKey はデータ放送のキーを押す
	Datacast    *bool `json:"datacast"`
	DatacastKey *int  `json:"datacastKey"`
	// Recorded はライブの代わりに流す録画。Position（秒）から流し、操作した人の視聴位置にもする
	Recorded *tvRecordedControl `json:"recorded"`
	// Transport は再生の操作（シーク・一時停止・再生・ライブへ戻る）
	Transport *tvTransportControl `json:"transport"`
}

type tvTransportControl struct {
	Action string `json:"action"`
	Wall   int64  `json:"wall"`
}

func (c tvTransportControl) valid() bool {
	switch c.Action {
	case tvSeek:
		return c.Wall > 0
	case tvPause, tvPlay, tvLive:
		return true
	}
	return false
}

type tvRecordedControl struct {
	ID          int64   `json:"id"`
	VideoFileID int64   `json:"videoFileId"`
	Position    float64 `json:"position"`
}

// tvRecordedInfo は TV で流す録画を確かめるために EPGStation から読むもの
type tvRecordedInfo struct {
	Name       string             `json:"name"`
	VideoFiles []archiveVideoFile `json:"videoFiles"`
}

// tvRecordedFor は TV で流す録画を EPGStation で確かめる。ファイルがその録画のものでなければ断る
func (srv *Server) tvRecordedFor(ctx context.Context, c tvRecordedControl) (*store.TVRecorded, int, error) {
	u := srv.cfg.EPGStationURL.JoinPath(recordedAPIPath(c.ID))
	u.RawQuery = "isHalfWidth=true"
	var rec tvRecordedInfo
	if err := srv.getJSON(ctx, u, &rec); err != nil {
		if isNotFound(err) {
			return nil, http.StatusNotFound, errRecordedNotFound
		}
		return nil, http.StatusBadGateway, errEPGStationUnavailable
	}
	if !slices.ContainsFunc(rec.VideoFiles, func(f archiveVideoFile) bool { return f.ID == c.VideoFileID }) {
		return nil, http.StatusNotFound, errors.New("録画のファイルが見つかりません。録画のページを開き直してください")
	}
	return &store.TVRecorded{ID: c.ID, VideoFileID: c.VideoFileID, Name: rec.Name, RequestedAt: time.Now().UnixMilli()}, 0, nil
}

// invalidReason は、TV の状態によらずに正しくない操作なら、その理由を返す（正しければ空）
func (c tvControl) invalidReason() string {
	if c.ChannelID != nil && *c.ChannelID <= 0 {
		return "チャンネルが正しくありません"
	}
	if c.DatacastKey != nil && (*c.DatacastKey < minDatacastKey || *c.DatacastKey > maxDatacastKey) {
		return "データ放送のキーが正しくありません"
	}
	if rc := c.Recorded; rc != nil && (rc.ID <= 0 || rc.VideoFileID <= 0 || math.IsNaN(rc.Position) || math.IsInf(rc.Position, 0) || rc.Position < 0) {
		return "録画が正しくありません"
	}
	if c.Transport != nil && !c.Transport.valid() {
		return "再生の操作が正しくありません"
	}
	// 再生の操作は、いま流しているものに対してだけする（チャンネルや録画を変えると一緒には送れない）
	if c.Transport != nil && (c.ChannelID != nil || c.Recorded != nil || c.Power != nil) {
		return "再生の操作は、チャンネルや電源と一緒には送れません"
	}
	if c.Audio != nil && !validTVAudio(*c.Audio) {
		return "音声が正しくありません"
	}
	// 流すものを変えると主音声に戻すので、一緒には選べない
	if c.Audio != nil && (c.ChannelID != nil || c.Recorded != nil || c.Power != nil) {
		return "音声は、チャンネルや電源と一緒には送れません"
	}
	if c.Recorded != nil && c.ChannelID != nil {
		return "チャンネルと録画は一緒に選べません"
	}
	return ""
}

// powerAfter は操作したあとの tv の電源
func (c tvControl) powerAfter(tv store.TV) bool {
	if c.Power != nil {
		return *c.Power
	}
	return tv.Power
}

// conflictReason は、いまの tv の状態ではできない操作なら、その理由を返す（できれば空）
func (c tvControl) conflictReason(tv store.TV) string {
	if (c.Transport != nil || c.Audio != nil) && !tv.Power {
		return errTVPowerOff.Error()
	}
	if c.Transport != nil && c.Transport.Action == tvLive && tv.Recorded != nil {
		return "録画にはライブの最新はありません。ライブに戻るときはチャンネルを選んでください"
	}
	usesDatacast := c.DatacastKey != nil || (c.Datacast != nil && *c.Datacast)
	if (c.ChannelID != nil || c.Recorded != nil || usesDatacast) && !c.powerAfter(tv) {
		return errTVPowerOff.Error()
	}
	// データ放送はライブだけ（録画を流しているあいだと、録画に切り替えるときは使えない）
	if usesDatacast && (c.Recorded != nil || (tv.Recorded != nil && c.ChannelID == nil)) {
		return "録画を流しているあいだは、データ放送は使えません"
	}
	return ""
}

// applyTo は settings に操作した分を反映したもの
func (c tvControl) applyTo(settings store.TVSettings) store.TVSettings {
	if c.Volume != nil {
		settings.Volume = *c.Volume
	}
	if c.Muted != nil {
		settings.Muted = *c.Muted
	}
	if c.Captions != nil {
		settings.Captions = *c.Captions
	}
	if c.Comments != nil {
		settings.Comments = *c.Comments
	}
	if c.Audio != nil {
		settings.Audio = ""
		if *c.Audio == store.TVSubAudio {
			settings.Audio = store.TVSubAudio
		}
	}
	if c.Quality != nil {
		settings.Quality = *c.Quality
	}
	return settings
}

// nextTVState は操作したあとの電源・チャンネル・録画。変わらなければ nil。
// 電源を入れたか、チャンネルか録画を変えた人（userID）を、そこからの視聴者にする
func (srv *Server) nextTVState(ctx context.Context, c tvControl, tv store.TV, recorded *store.TVRecorded, userID string) (*store.TVState, error) {
	power := c.powerAfter(tv)
	if power == tv.Power && c.ChannelID == nil && recorded == nil {
		return nil, nil
	}
	st := store.TVState{Power: power, ChannelID: tv.ChannelID, Recorded: tv.Recorded, OperatorID: userID}
	if c.ChannelID != nil {
		// チャンネルを選んだらライブに戻す
		st.ChannelID, st.Recorded = *c.ChannelID, nil
	}
	if recorded != nil {
		st.ChannelID, st.Recorded = 0, recorded
	}
	if power && st.ChannelID == 0 && st.Recorded == nil {
		ch, _, err := srv.homeChannel(ctx)
		if err != nil || ch == 0 {
			return nil, errors.New("最初に映すチャンネルを決められません。チャンネルを選んでください")
		}
		st.ChannelID = ch
	}
	return &st, nil
}

func (srv *Server) controlTV(w http.ResponseWriter, r *http.Request) {
	var c tvControl
	if !readJSON(w, r, &c) {
		return
	}
	tv, ok := srv.store.TV(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, store.ErrTVNotFound.Error())
		return
	}
	// つながっていない TV も、消すことだけはできる（つながったときに再生を始めないように）
	turningOff := c.Power != nil && !*c.Power
	if !srv.tvs.connected(tv.ID) && !turningOff {
		writeError(w, http.StatusConflict, errTVOffline.Error())
		return
	}
	if reason := c.invalidReason(); reason != "" {
		writeError(w, http.StatusBadRequest, reason)
		return
	}
	if reason := c.conflictReason(tv); reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	user := userFrom(r.Context())

	// 断るかどうかを先にすべて決め、そのあとで保存する（断った要求で設定や視聴位置だけが変わらないように）
	var recorded *store.TVRecorded
	if c.Recorded != nil {
		rec, code, err := srv.tvRecordedFor(r.Context(), *c.Recorded)
		if err != nil {
			writeError(w, code, err.Error())
			return
		}
		recorded = rec
	}
	state, err := srv.nextTVState(r.Context(), c, tv, recorded, user.ID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	settings := c.applyTo(tv.Settings)
	if settings != tv.Settings {
		if err := srv.store.SetTVSettings(tv.ID, settings); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if recorded != nil {
		// TV は操作した人の視聴位置から流し、流しながら視聴位置を進める
		if err := srv.store.SetProgress(user.ID, recorded.ID, c.Recorded.Position); err != nil {
			writeStoreError(w, err)
			return
		}
	}
	if state != nil {
		if err := srv.store.SetTVState(tv.ID, *state); err != nil {
			writeStoreError(w, err)
			return
		}
		srv.tvs.setNotice(tv.ID, "")
	}
	// データ放送はオフにしたら閉じる（次につけたときは出さずに始める）。録画に切り替えたときも閉じる
	if !c.powerAfter(tv) || recorded != nil {
		srv.tvs.setDatacast(tv.ID, false)
	} else if c.Datacast != nil {
		srv.tvs.setDatacast(tv.ID, *c.Datacast)
	}
	if c.DatacastKey != nil {
		srv.tvs.pressKey(tv.ID, *c.DatacastKey)
	}
	if c.Transport != nil {
		srv.tvs.command(tv.ID, c.Transport.Action, c.Transport.Wall)
	}
	srv.tvs.changed()
	latest, _ := srv.store.TV(tv.ID)
	writeJSON(w, http.StatusOK, srv.tvView(latest))
}

// ---- TV の認証 ----

// currentTV は Cookie（視聴用ページ）か Authorization: Bearer（kagami-tv）のトークンを持つ TV
func (srv *Server) currentTV(r *http.Request) (store.TV, bool) {
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return srv.store.TVByToken(token)
	}
	c, err := r.Cookie(tvCookieName)
	if err != nil {
		return store.TV{}, false
	}
	return srv.store.TVByToken(c.Value)
}

// tvOperator は TV がいま代わりに視聴している人。オフのとき、操作した人が消されたときは false。
// 権限は一般ユーザーに落とす（TV の前の人が、操作した管理者の権限を使えないように）
func (srv *Server) tvOperator(r *http.Request) (store.User, bool) {
	tv, ok := srv.currentTV(r)
	if !ok || !tv.Power || tv.OperatorID == "" {
		return store.User{}, false
	}
	u, ok := srv.store.User(tv.OperatorID)
	if !ok {
		return store.User{}, false
	}
	u.Role = store.Member
	return u, true
}

// requireViewer はログインしているか、オンの TV から視聴に要る操作（allow が true を返すもの）をしているときに通す。
// TV からのときは、操作した人（一般ユーザーの権限）として扱う。allow が nil ならそのルートは全部 TV から使える
func (srv *Server) requireViewer(allow func(*http.Request) bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := srv.currentUser(r)
		if !ok && (allow == nil || allow(r)) {
			u, ok = srv.tvOperator(r)
			// 消したあとに TV が再生を止めるとき、操作した人はもういない。登録した TV ならセッションの終了だけは通す
			if !ok && tvStopsSession(r) {
				_, ok = srv.currentTV(r)
				u = store.User{Role: store.Member}
			}
		}
		if !ok {
			writeError(w, http.StatusUnauthorized, "ログインしてください")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

func tvStopsSession(r *http.Request) bool {
	return r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/play/sessions/") &&
		strings.Count(r.URL.Path, "/") == 4
}

// tvEPGAllowed は TV から読めるチャンネルと番組の情報と、流している録画とそのファイル
func (srv *Server) tvEPGAllowed(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	p := epgPath(r.URL.Path)
	if p == "/api/channels" || strings.HasPrefix(p, "/api/channels/") || strings.HasPrefix(p, "/api/schedules") {
		return true
	}
	rec, ok := srv.tvRecorded(r)
	if !ok {
		return false
	}
	video := "/api/videos/" + strconv.FormatInt(rec.VideoFileID, 10)
	return p == recordedAPIPath(rec.ID) || p == video || p == video+"/duration"
}

// tvRecordedAllowed は Kagami の録画の API（/api/kagami/recorded/{id}/...）のうち、TV が流している録画のものだけを通す
func (srv *Server) tvRecordedAllowed(r *http.Request) bool {
	rec, ok := srv.tvRecorded(r)
	return ok && r.PathValue("id") == strconv.FormatInt(rec.ID, 10)
}

// tvLiveAllowed は Kagami のライブの API（/api/kagami/live/{channelId}/...）のうち、TV が流しているチャンネルのものだけを通す
func (srv *Server) tvLiveAllowed(r *http.Request) bool {
	tv, ok := srv.currentTV(r)
	return ok && tv.Power && tv.Recorded == nil && tv.ChannelID != 0 &&
		r.PathValue("channelId") == strconv.FormatInt(tv.ChannelID, 10)
}

// tvRecorded は、リクエストした TV がオンで録画を流していれば、その録画
func (srv *Server) tvRecorded(r *http.Request) (store.TVRecorded, bool) {
	tv, ok := srv.currentTV(r)
	if !ok || !tv.Power || tv.Recorded == nil {
		return store.TVRecorded{}, false
	}
	return *tv.Recorded, true
}

// tvPlayAllowed は TV から使える再生の操作（自分のセッションの状態・HLS・データ放送と、画質の一覧）
func tvPlayAllowed(r *http.Request) bool {
	p := r.URL.Path
	return strings.HasPrefix(p, "/api/play/sessions/") || (r.Method == http.MethodGet && p == "/api/play/qualities")
}
