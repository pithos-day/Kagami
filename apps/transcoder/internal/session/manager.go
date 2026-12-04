// Package session は視聴セッションと変換パイプラインの対応を管理する。
//
// セッションは視聴者 1 人ぶんで、heartbeat が途切れると終わる。
// 同じ放送局・画質のライブは 1 本のパイプラインを共有し、最後の視聴者がいなくなった時点でチューナーを返す。
package session

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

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
	// ライブの受信状況。録画は nil
	Signal() *media.Signal
}

type Starter func(src media.Source, q media.Quality, dir string) Pipeline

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
	pipeline Pipeline
	viewers  int
	// トップページで流しているだけでなく、選んで見ている人の数
	watchers int
}

type session struct {
	id       string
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

	// tunerBusy は空いているチューナーがないとき true を返す。nil なら常に空きがあるとみなす
	tunerBusy func() bool

	mu        sync.Mutex
	sessions  map[string]*session
	pipelines map[string]*pipelineEntry
}

func NewManager(start Starter, workDir string, timeout time.Duration, logger *slog.Logger) *Manager {
	return &Manager{
		start:     start,
		workDir:   workDir,
		timeout:   timeout,
		now:       time.Now,
		logger:    logger,
		sessions:  map[string]*session{},
		pipelines: map[string]*pipelineEntry{},
	}
}

// SetTunerBusy は、空いているチューナーがあるかを調べる関数を設定する
func (m *Manager) SetTunerBusy(f func() bool) { m.tunerBusy = f }

// Create はセッションを作る。共有できる変換がすでにあれば相乗りする
func (m *Manager) Create(src media.Source, q media.Quality, viewer string) string {
	// トップページで流しているだけの再生は、見る人が選んだライブに必ず譲る。
	// Mirakurun の優先度は 0 未満にできず、同じ優先度では奪い合えないので、ここで止める
	yield := src.Kind == media.Live && !src.Ambient && m.tunerBusy != nil && m.tunerBusy()

	m.mu.Lock()
	defer m.mu.Unlock()

	if yield {
		m.stopAmbientLocked(src.ChannelID)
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
		entry = &pipelineEntry{key: key, source: src, pipeline: m.start(src, q, filepath.Join(m.workDir, newID()))}
		m.pipelines[key] = entry
		m.logger.Info("変換を開始しました", "key", key)
	}
	entry.viewers++
	if !src.Ambient {
		entry.watchers++
	}
	m.sessions[id] = &session{id: id, entry: entry, lastSeen: m.now(), viewer: viewer, source: src, quality: q.Name}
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

// List は今のセッションの一覧。ID は含めない（知っている人だけが操作できるようにする）
func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	infos := make([]Info, 0, len(m.sessions))
	for _, s := range m.sessions {
		infos = append(infos, Info{Viewer: s.viewer, Source: s.source, Quality: s.quality, Status: stateOf(s.entry.pipeline).Status})
	}
	return infos
}

// Expire は heartbeat が途切れたセッションを終える。定期的に呼ぶ
func (m *Manager) Expire() {
	m.mu.Lock()
	defer m.mu.Unlock()
	deadline := m.now().Add(-m.timeout)
	for _, s := range m.sessions {
		if s.lastSeen.Before(deadline) {
			m.logger.Info("heartbeat が途切れたセッションを終了します", "key", s.entry.key)
			m.removeSessionLocked(s)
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
	s.entry.viewers--
	if !s.source.Ambient {
		s.entry.watchers--
	}
	// 最後の視聴者がいなくなったら、すぐに止めてチューナーを返す
	if s.entry.viewers <= 0 {
		m.removePipelineLocked(s.entry)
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

// ErrUndescrambled は受信した放送のスクランブルが解除されていないとき
const ErrUndescrambled = "放送のスクランブルを解除できていません（Mirakurun が B-CAS カードを読めていない可能性があります）"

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
		return State{Status: Failed, Error: ErrUndescrambled, Signal: signal}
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
