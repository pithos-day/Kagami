// Package archive は、録画の TS を保存用の mp4 にエンコードし、字幕と副音声を別のファイルに残す。
//
// 録画中の番組は、録画ファイルを追いかけて録画と同時にエンコードする（Follow）。録画が終わってから少しで mp4 ができる。
// ジョブは録画ごとに持ち、いくつでも同時に動かせる。どの録画をいつエンコードするかは server が決め、
// できた mp4 は EPGStation にエンコード済みのファイルとして登録する。
// 字幕（captions.json）と副音声（sub.m4a）は server が取りに来て保存し、終わったらジョブを消す。
//
// 終わった番組は、視聴したときに受信した TS から保存できる（Source が SourceRawTS、raw.go）。
package archive

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
)

// Request は 1 本のエンコードの依頼
type Request struct {
	RecordedID  int64 `json:"recordedId"`
	VideoFileID int64 `json:"videoFileId"`
	// EPGStation に登録する mp4 のファイル名
	FileName string `json:"fileName"`
	// 番組情報で二か国語（デュアルモノ）とされているか。副音声を残すかどうかの判断に使う
	DualMono bool `json:"dualMono"`
	// true なら EPGStation に登録せず、検証までで終える（動作確認用）
	DryRun bool `json:"dryRun"`
	// Follow は録画中のファイルを、録画が終わるまで追いかけて読む
	Follow bool `json:"follow"`
	// 録画のチャンネルと番組の開始時刻（ミリ秒）。番組の途中から録画が始まったとき、その前を視聴した分を足すのに使う
	ChannelID      int64 `json:"channelId,omitempty"`
	ProgramStartAt int64 `json:"programStartAt,omitempty"`
	// Source が SourceRawTS なら、録画ではなく視聴したときに受信した TS の From〜To（ミリ秒）をエンコードする。
	// 途切れているところは黒い画面と無音で埋める。AllowGaps でなければ、途切れていると始めない
	Source    string `json:"source,omitempty"`
	From      int64  `json:"from,omitempty"`
	To        int64  `json:"to,omitempty"`
	AllowGaps bool   `json:"allowGaps,omitempty"`
}

// SourceRawTS は視聴したときに受信した TS から保存するジョブ
const SourceRawTS = "rawts"

// State はジョブの状態
type State string

const (
	Running State = "running"
	Done    State = "done"
	Failed  State = "failed"
)

// Status はジョブの状態。server が定期的に読む
type Status struct {
	RecordedID int64 `json:"recordedId"`
	State      State `json:"state"`
	// 読み終えた TS の割合（0〜1）
	Progress float64 `json:"progress"`
	Error    string  `json:"error,omitempty"`
	// やり直しても同じ結果になる失敗（スクランブルが解除されていない、長さが合わないなど）
	Permanent bool `json:"permanent,omitempty"`
	// 字幕・文字スーパーのデータの数（0 なら字幕のない番組）
	Captions int `json:"captions"`
	// 副音声を残したか
	SubAudio bool `json:"subAudio"`
	// mp4 の長さ（秒）
	Duration float64 `json:"duration"`
	// TSStartAt は録画の TS の先頭の放送時刻（ミリ秒）。録画を追いかけたジョブで分かったときだけ、ジョブの途中から入る
	TSStartAt int64 `json:"tsStartAt,omitempty"`
	// VideoStartAt は mp4 の先頭の放送時刻（ミリ秒）。分からなければ 0
	VideoStartAt int64 `json:"videoStartAt,omitempty"`
	// Gaps は途切れを黒い画面と無音で埋めた区間（mp4 の先頭からの秒）
	Gaps [][2]float64 `json:"gaps,omitempty"`
	// Follow は録画中のファイルを追いかけているジョブ
	Follow bool `json:"follow"`
}

// 取り出してよいファイル。パスの外を読ませないよう、名前を固定する
const (
	CaptionsFile = "captions.json"
	SubAudioFile = "sub.m4a"
)

var ErrBusy = errors.New("この録画はもうエンコードしています")

// Follower は録画中のファイルを追いかけて読む（media.Runtime）
type Follower interface {
	// FollowRecording は録画中のファイルを先頭から、録画が終わるまで読む
	FollowRecording(ctx context.Context, videoFileID int64) (io.ReadCloser, error)
	// RecordingFinished は録画が終わったか。分からなければ false
	RecordingFinished(ctx context.Context, videoFileID int64) bool
}

type Tools struct {
	FFmpeg   string
	FFprobe  string
	TSReadEx string
}

type Manager struct {
	dir           string
	tools         Tools
	epgStationURL string
	follower      Follower
	logger        *slog.Logger
	// raw は視聴したときに受信した TS。nil なら録画の前に足さず、終わった番組も保存できない
	raw RawTS
	// 変換設定（SetEncoding で決める）。空なら既定の値
	encoding encoding.Archive
	// GPU で変換するときのデバイス
	vaapiDevice string
	now         func() time.Time
	// EPGStation への登録をリトライするまでの時間。0 なら uploadRetryFirst と uploadRetryMax（テストで縮める）
	uploadRetryFirst, uploadRetryMax time.Duration

	mu   sync.Mutex
	jobs map[int64]*job
}

type job struct {
	status Status
	cancel context.CancelFunc
	done   chan struct{}
}

// New は作業用のディレクトリを空にして Manager を作る。
// 前回の途中で終わったジョブは残さない（server が失敗とみなしてやり直す）
func New(dir string, tools Tools, epgStationURL string, follower Follower, logger *slog.Logger) (*Manager, error) {
	// dir はマウントしたボリュームのことがあるので、dir そのものではなく中身を消す
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return nil, err
		}
	}
	return &Manager{dir: dir, tools: tools, epgStationURL: epgStationURL, follower: follower, logger: logger, now: time.Now, jobs: map[int64]*job{}}, nil
}

// SetEncoding は変換設定と、GPU で変換するときのデバイスを決める。ジョブを始める前に呼ぶ
func (m *Manager) SetEncoding(s encoding.Archive, vaapiDevice string) {
	m.encoding, m.vaapiDevice = s, vaapiDevice
}

func (m *Manager) settings() encoding.Archive {
	if m.encoding.Encoder == "" {
		return encoding.Defaults().Archive
	}
	return m.encoding
}

// Start はエンコードを始める。同じ録画のジョブが残っていれば（終わっていても）、消すまでは始めない
func (m *Manager) Start(req Request) error {
	if req.RecordedID <= 0 || (req.VideoFileID <= 0 && req.Source != SourceRawTS) {
		return errors.New("recordedId と videoFileId が要ります")
	}
	if !req.DryRun && req.FileName == "" {
		return errors.New("fileName が要ります")
	}
	if req.Source == SourceRawTS {
		if err := m.checkRaw(req); err != nil {
			return err
		}
	} else if req.Source != "" {
		return errors.New("source が正しくありません")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs[req.RecordedID] != nil {
		return ErrBusy
	}
	if req.Follow && m.follower == nil {
		return errors.New("録画中のファイルを追いかけられません")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{status: Status{RecordedID: req.RecordedID, State: Running, Follow: req.Follow}, cancel: cancel, done: make(chan struct{})}
	m.jobs[req.RecordedID] = j
	go func() {
		defer close(j.done)
		result, err := m.encode(ctx, req, m.jobDir(req.RecordedID), func(p float64) {
			m.mu.Lock()
			j.status.Progress = p
			m.mu.Unlock()
		})
		m.mu.Lock()
		defer m.mu.Unlock()
		if err != nil {
			j.status.State = Failed
			j.status.Error = err.Error()
			var p permanentError
			j.status.Permanent = errors.As(err, &p)
			m.logger.Warn("録画をエンコードできませんでした", "recordedId", req.RecordedID, "err", err)
			return
		}
		j.status.State = Done
		j.status.Progress = 1
		j.status.Captions = result.captions
		j.status.SubAudio = result.subAudio
		j.status.Duration = result.duration
		j.status.VideoStartAt = result.videoStartAt
		j.status.Gaps = result.gaps
		m.logger.Info("録画をエンコードしました", "recordedId", req.RecordedID, "duration", result.duration,
			"captions", result.captions, "subAudio", result.subAudio)
	}()
	return nil
}

// update はジョブの途中で分かったことを状態に書く
func (m *Manager) update(recordedID int64, f func(*Status)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.jobs[recordedID]; j != nil {
		f(&j.status)
	}
}

// Status は録画のジョブの状態を返す。なければ false
func (m *Manager) Status(recordedID int64) (Status, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[recordedID]
	if j == nil {
		return Status{}, false
	}
	return j.status, true
}

// List は全部のジョブの状態を、録画の ID の順に返す
func (m *Manager) List() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, 0, len(m.jobs))
	for _, j := range m.jobs {
		out = append(out, j.status)
	}
	slices.SortFunc(out, func(a, b Status) int { return cmp.Compare(a.RecordedID, b.RecordedID) })
	return out
}

// File は終わったジョブのファイルのパスを返す
func (m *Manager) File(recordedID int64, name string) (string, bool) {
	if name != CaptionsFile && name != SubAudioFile {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.jobs[recordedID]; j == nil || j.status.State != Done {
		return "", false
	}
	path := filepath.Join(m.jobDir(recordedID), name)
	if _, err := os.Stat(path); err != nil {
		return "", false
	}
	return path, true
}

// Delete はジョブを止めて（終わっていればそのまま）作業用のファイルを消す
func (m *Manager) Delete(recordedID int64) bool {
	m.mu.Lock()
	j := m.jobs[recordedID]
	m.mu.Unlock()
	if j == nil {
		return false
	}
	j.cancel()
	<-j.done
	m.mu.Lock()
	if m.jobs[recordedID] == j {
		delete(m.jobs, recordedID)
	}
	m.mu.Unlock()
	if err := os.RemoveAll(m.jobDir(recordedID)); err != nil {
		m.logger.Warn("エンコードの作業ファイルを消せませんでした", "err", err)
	}
	return true
}

// Close は動いているジョブを止める
func (m *Manager) Close() {
	m.mu.Lock()
	jobs := make([]*job, 0, len(m.jobs))
	for _, j := range m.jobs {
		jobs = append(jobs, j)
	}
	m.mu.Unlock()
	for _, j := range jobs {
		j.cancel()
		<-j.done
	}
}

func (m *Manager) jobDir(recordedID int64) string {
	return filepath.Join(m.dir, strconv.FormatInt(recordedID, 10))
}

// permanentError は、やり直しても同じ結果になる失敗
type permanentError struct{ msg string }

func (e permanentError) Error() string { return e.msg }
