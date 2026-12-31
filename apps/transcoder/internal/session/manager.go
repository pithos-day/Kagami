// Package session は視聴セッションと変換パイプラインの対応を管理する。
//
// セッションは視聴者 1 人ぶんで、heartbeat が途切れると終わる。
// 同じ放送局・画質のライブは 1 本のパイプラインを共有し、最後の視聴者がいなくなった時点でチューナーを返す。
//
// 録画中のチャンネルは、見ている人がいなくても既定の画質のライブのパイプラインを持ち続け（hold）、巻き戻し用のセグメントを作る。
// ライブの変換がなければ、録画中のファイルを追いかけて変換する（feed）。feed は録画が終わると止まるので、
// まだ見ている人がいればチューナーからのライブの変換に差し替える。セッションはパイプラインの入れ物を指しているので、
// 差し替えても見ている人はそのまま続けられる
//
// ライブを選んで見ていた人がいなくなっても、linger の間は受信を続ける（リロードやページの行き来で、巻き戻し用のセグメントが途切れないように）。
// その間に同じ変換を見に来れば相乗りする。チューナーが足りなければ、ほかのチャンネルを見る人に譲って止める
package session

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/datacast"
	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
)

// Pipeline は media.Pipeline のうち、ここで使う部分。テストでは偽物に差し替える
type Pipeline interface {
	Dir() string
	Ready() <-chan struct{}
	Done() <-chan struct{}
	Err() error
	Stop()
	// 録画の実際の開始位置（秒）。ライブは 0
	StartPosition() float64
	// ライブ（と録画中のファイルからの feed）の受信状況。録画の再生は nil
	Signal() *media.Signal
	// データ放送のパケットの配り先。録画は nil
	Datacast() *datacast.Hub
}

type Starter func(src media.Source, q media.Quality, dir string) Pipeline

// FeedStarter は録画中のファイルから、key の巻き戻し用のセグメントを作るパイプラインを始める
type FeedStarter func(rec media.Recording, key string, q media.Quality, dir string) Pipeline

// feedRetry は feed が失敗したとき、作り直すまで待つ時間
const feedRetry = time.Minute

type Status string

const (
	Starting Status = "starting"
	Ready    Status = "ready"
	Failed   Status = "error"
)

type State struct {
	Status Status `json:"status"`
	Error  string `json:"error,omitempty"`
	// 準備ができたときの、録画の実際の開始位置（秒）
	StartPosition float64 `json:"startPosition"`
	// ライブの受信状況（チューナーの受信が悪いとパケットが欠ける）
	Signal *media.Signal `json:"signal,omitempty"`
}

var ErrNotFound = errors.New("セッションがありません（時間切れか、サーバーが再起動しました）")

type pipelineEntry struct {
	key      string
	source   media.Source
	quality  media.Quality
	pipeline Pipeline
	// refs はこの変換を使っているものの数（セッションの数と、録画中のための hold（1）の合計）。
	// linger 中は 0 にして、期限まで止めずに残す（lingering を参照）
	refs int
	// watchers はトップページで流しているだけでなく、選んで見ている人の数
	watchers int
	// held は録画中なので、見ている人がいなくても止めない
	held bool
	// feed は録画中のファイルからの変換（ライブの変換ではない）
	feed bool
	// lingerUntil は見ている人がいなくなったあと、受信を続ける期限。ゼロなら続けていない
	lingerUntil time.Time
}

// lingering は見ている人がいないが、期限まで受信を続けている
func (e *pipelineEntry) lingering() bool { return e.refs <= 0 && !e.lingerUntil.IsZero() }

// sessionCount は refs から hold の分を除いた、セッションの数
func (e *pipelineEntry) sessionCount() int {
	if e.held {
		return e.refs - 1
	}
	return e.refs
}

type session struct {
	id string
	// seq は作った順の番号。一覧を見始めた順に並べるのに使う
	seq      uint64
	entry    *pipelineEntry
	lastSeen time.Time
	// 視聴している人。Kagami の server が付ける名前で、transcoder は表示に使うだけ
	viewer  string
	source  media.Source
	quality string
}

// Info は視聴中のセッションの情報。チューナーを誰が使っているかの表示に使う
type Info struct {
	Viewer  string       `json:"viewer"`
	Source  media.Source `json:"source"`
	Quality string       `json:"quality"`
	Status  Status       `json:"status"`
}

type Manager struct {
	start   Starter
	workDir string
	timeout time.Duration
	now     func() time.Time
	logger  *slog.Logger

	// tunerBusy は channelID を受信できるチューナーに空きがないとき true を返す。nil なら常に空きがあるとみなす
	tunerBusy func(channelID int64) bool

	// startFeed と feedQuality は録画中のチャンネルの巻き戻し用。startFeed が nil なら作らない
	startFeed   FeedStarter
	feedQuality media.Quality

	// linger はライブを見ていた人がいなくなってから、受信を続ける時間。0 ならすぐ止める
	linger time.Duration

	mu        sync.Mutex
	sessions  map[string]*session
	lastSeq   uint64
	pipelines map[string]*pipelineEntry
	// feedFailedAt は feed が失敗した時刻（すぐに作り直し続けないように）
	feedFailedAt map[string]time.Time
}

func NewManager(start Starter, workDir string, timeout time.Duration, logger *slog.Logger) *Manager {
	return &Manager{
		start:        start,
		workDir:      workDir,
		timeout:      timeout,
		now:          time.Now,
		logger:       logger,
		sessions:     map[string]*session{},
		pipelines:    map[string]*pipelineEntry{},
		feedFailedAt: map[string]time.Time{},
	}
}

// SetLinger は、ライブを見ていた人がいなくなってから d の間は受信を続けるようにする
func (m *Manager) SetLinger(d time.Duration) { m.linger = d }

// SetFeed は録画中のチャンネルで、巻き戻し用のセグメントを q の画質で作るようにする
func (m *Manager) SetFeed(start FeedStarter, q media.Quality) {
	m.startFeed, m.feedQuality = start, q
}

// Reconcile は録画中の一覧に合わせて、録画中のチャンネルのパイプラインを持ち、録画が終わったチャンネルの分を放す。定期的に呼ぶ
func (m *Manager) Reconcile(recs []media.Recording) {
	if m.startFeed == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	want := map[string]media.Recording{}
	for _, r := range recs {
		src := media.Source{Kind: media.Live, ChannelID: r.ChannelID}
		key, _ := src.ShareKey(m.feedQuality.Name)
		if _, ok := want[key]; !ok {
			want[key] = r
		}
	}
	// 終わった feed を差し替えるか片付け、録画が終わったチャンネルを放す
	for key, e := range m.pipelines {
		m.settleFeedLocked(e)
		if _, ok := want[key]; !ok && e.held && m.pipelines[key] == e {
			e.held = false
			m.releaseLocked(e)
		}
	}
	for key, r := range want {
		e := m.pipelines[key]
		if e != nil && isDone(e.pipeline) {
			m.removePipelineLocked(e)
			e = nil
		}
		if e == nil {
			if now.Sub(m.feedFailedAt[key]) < feedRetry {
				continue
			}
			src := media.Source{Kind: media.Live, ChannelID: r.ChannelID}
			e = &pipelineEntry{key: key, source: src, quality: m.feedQuality, feed: true,
				pipeline: m.startFeed(r, key, m.feedQuality, filepath.Join(m.workDir, newID()))}
			m.pipelines[key] = e
			m.logger.Info("録画中のファイルから巻き戻し用の変換を始めました", "key", key, "videoFileId", r.VideoFileID)
		}
		if !e.held {
			e.held = true
			e.refs++
			e.lingerUntil = time.Time{}
		}
	}
}

// settleFeedLocked は録画が終わって止まった feed を、見ている人がいればライブの変換に差し替え、いなければ片付ける
func (m *Manager) settleFeedLocked(e *pipelineEntry) {
	if !e.feed || !isDone(e.pipeline) || m.pipelines[e.key] != e {
		return
	}
	if e.pipeline.Err() != nil {
		m.feedFailedAt[e.key] = m.now()
	}
	if e.sessionCount() <= 0 {
		e.held = false
		m.removePipelineLocked(e)
		return
	}
	old := e.pipeline
	go old.Stop()
	e.feed = false
	e.pipeline = m.start(e.source, e.quality, filepath.Join(m.workDir, newID()))
	m.logger.Info("録画からの変換が終わったので、ライブの変換に切り替えました", "key", e.key)
}

// releaseLocked は hold かセッションの分を 1 つ減らし、誰もいなくなったら止める
func (m *Manager) releaseLocked(e *pipelineEntry) {
	e.refs--
	if e.refs <= 0 {
		m.removePipelineLocked(e)
	}
}

// SetTunerBusy は、空いているチューナーがあるかを調べる関数を設定する
func (m *Manager) SetTunerBusy(f func(channelID int64) bool) { m.tunerBusy = f }

// Create はセッションを作る。共有できる変換がすでにあれば相乗りする
func (m *Manager) Create(src media.Source, q media.Quality, viewer string) string {
	// トップページで流しているだけの再生は、見る人が選んだライブに必ず譲る。
	// Mirakurun の優先度は 0 未満にできず、同じ優先度では奪い合えないので、ここで止める
	// 見る人がいなくなって受信を続けているだけの変換は、トップページの再生にも譲る
	busy := src.Kind == media.Live && m.tunerBusy != nil && m.tunerBusy(src.ChannelID)

	m.mu.Lock()
	defer m.mu.Unlock()

	if busy {
		m.stopLingeringLocked(src.ChannelID)
		if !src.Ambient {
			m.stopAmbientLocked(src.ChannelID)
		}
	}

	id := newID()
	key, shareable := src.ShareKey(q.Name)
	if !shareable {
		key = "session:" + id
	}

	entry, ok := m.pipelines[key]
	// 失敗して止まったパイプラインには相乗りせず、作り直す
	if ok && isDone(entry.pipeline) {
		m.removePipelineLocked(entry)
		ok = false
	}
	if !ok {
		entry = &pipelineEntry{key: key, source: src, quality: q, pipeline: m.start(src, q, filepath.Join(m.workDir, newID()))}
		m.pipelines[key] = entry
		m.logger.Info("変換を開始しました", "key", key)
	}
	if entry.lingering() {
		m.logger.Info("受信を続けていた変換に戻りました", "key", key)
	}
	entry.refs++
	// トップページで流すだけの再生は期限を消さない（それが終われば、残りの期限まで受信を続ける）
	if !src.Ambient {
		entry.lingerUntil = time.Time{}
	}
	if !src.Ambient {
		entry.watchers++
	}
	m.lastSeq++
	m.sessions[id] = &session{id: id, seq: m.lastSeq, entry: entry, lastSeen: m.now(), viewer: viewer, source: src, quality: q.Name}
	return id
}

// Heartbeat はセッションを延長して、今の状態を返す
func (m *Manager) Heartbeat(id string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return State{}, ErrNotFound
	}
	s.lastSeen = m.now()
	// 録画が終わって feed が止まったら、次の Reconcile を待たずにライブに切り替える（止まったままにしない）
	m.settleFeedLocked(s.entry)
	return stateOf(s.entry.pipeline), nil
}

// Dir はセッションの HLS の出力先を返す
func (m *Manager) Dir(id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return "", ErrNotFound
	}
	return s.entry.pipeline.Dir(), nil
}

// LiveKey はライブのセッションなら、タイムシフトのキー（共有している変換のキー）を返す
func (m *Manager) LiveKey(id string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return "", false, ErrNotFound
	}
	return s.entry.key, s.source.Kind == media.Live, nil
}

// Datacast はライブのセッションのデータ放送のパケットの配り先を返す。録画なら nil。
// 録画中のファイルからの変換がライブの変換に差し替わると、前の配り先は閉じる（受け手はもう一度取り直す）
func (m *Manager) Datacast(id string) (*datacast.Hub, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return nil, ErrNotFound
	}
	if s.source.Kind != media.Live {
		return nil, nil
	}
	return s.entry.pipeline.Datacast(), nil
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return ErrNotFound
	}
	m.removeSessionLocked(s)
	return nil
}

// List は今のセッションの一覧を、見始めた順に返す（map の順のままだと、取得するたびに表示の並びが変わる）。
// ID は含めない（知っている人だけが操作できるようにする）
func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	sessions := slices.SortedFunc(maps.Values(m.sessions), func(a, b *session) int { return cmp.Compare(a.seq, b.seq) })
	infos := make([]Info, 0, len(sessions))
	for _, s := range sessions {
		infos = append(infos, Info{Viewer: s.viewer, Source: s.source, Quality: s.quality, Status: stateOf(s.entry.pipeline).Status})
	}
	return infos
}

// Expire は heartbeat が途切れたセッションを終え、受信を続ける期限が過ぎたか止まった変換を片付ける。定期的に呼ぶ
func (m *Manager) Expire() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	deadline := now.Add(-m.timeout)
	for _, s := range m.sessions {
		if s.lastSeen.Before(deadline) {
			m.logger.Info("heartbeat が途切れたセッションを終了します", "key", s.entry.key)
			m.removeSessionLocked(s)
		}
	}
	for _, e := range m.pipelines {
		switch {
		case !e.lingering():
		case !now.Before(e.lingerUntil) || isDone(e.pipeline):
			m.logger.Info("見る人が戻らなかったので、受信をやめます", "key", e.key)
			m.removePipelineLocked(e)
		case m.otherStartingLocked(e.source.ChannelID):
			// 先にほかのチャンネルを開いてから前のチャンネルを閉じたとき。チューナーを待っているかもしれないので譲る
			m.logger.Info("ほかのチャンネルの変換が準備中なので、受信を続けていた変換を止めます", "key", e.key)
			m.removePipelineLocked(e)
		}
	}
}

// Close は全部のパイプラインを止めて、ffmpeg の終了を待つ
func (m *Manager) Close() {
	m.mu.Lock()
	entries := make([]*pipelineEntry, 0, len(m.pipelines))
	for _, e := range m.pipelines {
		entries = append(entries, e)
	}
	m.sessions = map[string]*session{}
	m.pipelines = map[string]*pipelineEntry{}
	m.mu.Unlock()

	var wg sync.WaitGroup
	for _, e := range entries {
		wg.Go(e.pipeline.Stop)
	}
	wg.Wait()
}

func (m *Manager) removeSessionLocked(s *session) {
	delete(m.sessions, s.id)
	if !s.source.Ambient {
		s.entry.watchers--
	}
	// ライブを選んで見ていた最後の人なら、しばらく受信を続ける（リロードしても巻き戻し用のセグメントが途切れないように）
	// （受信を続けている間にトップページで流していた再生が終わったときも、残りの期限まで続ける）。
	// ほかのチャンネルの変換が準備中なら、チューナーを待っているかもしれないので続けない
	e := s.entry
	if e.refs == 1 && !isDone(e.pipeline) && m.pipelines[e.key] == e && !m.otherStartingLocked(e.source.ChannelID) {
		switch {
		case !s.source.Ambient && s.source.Kind == media.Live && m.linger > 0:
			e.refs = 0
			e.lingerUntil = m.now().Add(m.linger)
			m.logger.Info("見る人がいなくなりましたが、しばらく受信を続けます", "key", e.key, "until", e.lingerUntil)
			return
		case !e.lingerUntil.IsZero() && m.now().Before(e.lingerUntil):
			e.refs = 0
			return
		}
	}
	// 最後の視聴者がいなくなったら、すぐに止めてチューナーを返す（録画中の hold があれば止めない）
	m.releaseLocked(e)
}

// YieldTuner はチューナーをほかのこと（受信状況の測定など）に使うため、channelID 以外のチャンネルで、
// 見る人がいなくなって受信を続けているだけの変換を止める
func (m *Manager) YieldTuner(channelID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLingeringLocked(channelID)
}

// otherStartingLocked は channelID 以外のチャンネルで、見る人がいるのに準備中のライブの変換があれば true
// （チューナーが空くのを待っているかもしれない）。録画中のファイルからの変換はチューナーを使わないので除く
func (m *Manager) otherStartingLocked(channelID int64) bool {
	for _, e := range m.pipelines {
		if e.source.Kind != media.Live || e.feed || e.source.ChannelID == channelID || e.refs <= 0 || isDone(e.pipeline) {
			continue
		}
		select {
		case <-e.pipeline.Ready():
		default:
			return true
		}
	}
	return false
}

// stopLingeringLocked は channelID 以外のチャンネルで、受信を続けているだけの変換を止める（同じチャンネルならチューナーを共有できる）
func (m *Manager) stopLingeringLocked(channelID int64) {
	for _, e := range m.pipelines {
		if e.lingering() && e.source.ChannelID != channelID {
			m.logger.Info("チューナーを譲るため、受信を続けていた変換を止めます", "key", e.key)
			m.removePipelineLocked(e)
		}
	}
}

// stopAmbientLocked は channelID 以外のチャンネルで流しておくだけの変換を止める（同じチャンネルならチューナーを共有できる）。
// 選んで見ている人がいる変換は止めない。そのセッションも消すので、トップページは次の heartbeat で止まったことに気づく
func (m *Manager) stopAmbientLocked(channelID int64) {
	for _, s := range m.sessions {
		if s.source.Ambient && s.entry.watchers == 0 && s.entry.source.ChannelID != channelID {
			m.logger.Info("視聴のためにトップページの再生を止めます", "key", s.entry.key)
			m.removeSessionLocked(s)
		}
	}
}

func (m *Manager) removePipelineLocked(e *pipelineEntry) {
	if m.pipelines[e.key] == e {
		delete(m.pipelines, e.key)
	}
	// Stop は ffmpeg の終了を待つので、ロックの外で行う
	go e.pipeline.Stop()
	m.logger.Info("変換を停止しました", "key", e.key)
}

// undescrambledMessage は受信した放送のスクランブルが解除されていないときの State.Error
const undescrambledMessage = "放送のスクランブルを解除できていません（Mirakurun が B-CAS カードを読めていない可能性があります）"

// stateOf は変換の状態。受信状況は準備中や失敗時も返す（受信が悪くて始まらないときに分かるように）
func stateOf(p Pipeline) State {
	signal := p.Signal()
	if err := p.Err(); err != nil {
		return State{Status: Failed, Error: err.Error(), Signal: signal}
	}
	select {
	case <-p.Ready():
		return State{Status: Ready, StartPosition: p.StartPosition(), Signal: signal}
	default:
	}
	if isDone(p) {
		return State{Status: Failed, Error: "変換が準備前に終了しました", Signal: signal}
	}
	if signal != nil && signal.Undescrambled() {
		// 待っても映像は出ないので、タイムアウトを待たずに理由を返す
		return State{Status: Failed, Error: undescrambledMessage, Signal: signal}
	}
	return State{Status: Starting, Signal: signal}
}

func isDone(p Pipeline) bool {
	select {
	case <-p.Done():
		return true
	default:
		return false
	}
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
