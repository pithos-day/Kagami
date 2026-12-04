// Package archive は、録画の TS を保存用の mp4 にエンコードし、字幕と副音声を別のファイルに残す。
//
// 一度に 1 本だけエンコードする。どの録画をいつエンコードするかは server が決め、
// できた mp4 は EPGStation にエンコード済みのファイルとして登録する。
// 字幕（captions.json）と副音声（sub.m4a）は server が取りに来て保存し、終わったらジョブを消す。
package archive

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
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
}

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
}

// 取り出してよいファイル。パスの外を読ませないよう、名前を固定する
const (
	CaptionsFile = "captions.json"
	SubAudioFile = "sub.m4a"
)

var ErrBusy = errors.New("ほかの録画をエンコードしています")

type Tools struct {
	FFmpeg   string
	FFprobe  string
	TSReadEx string
}

type Manager struct {
	dir           string
	tools         Tools
	epgStationURL string
	logger        *slog.Logger

	mu  sync.Mutex
	job *job
}

type job struct {
	status Status
	cancel context.CancelFunc
	done   chan struct{}
}

// New は作業用のディレクトリを空にして Manager を作る。
// 前回の途中で終わったジョブは残さない（server が失敗とみなしてやり直す）
func New(dir string, tools Tools, epgStationURL string, logger *slog.Logger) (*Manager, error) {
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
	return &Manager{dir: dir, tools: tools, epgStationURL: epgStationURL, logger: logger}, nil
}

// Start はエンコードを始める。終わったジョブが残っていても、消すまでは次を始めない
func (m *Manager) Start(req Request) error {
	if req.RecordedID <= 0 || req.VideoFileID <= 0 {
		return errors.New("recordedId と videoFileId が要ります")
	}
	if !req.DryRun && req.FileName == "" {
		return errors.New("fileName が要ります")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil {
		return ErrBusy
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{status: Status{RecordedID: req.RecordedID, State: Running}, cancel: cancel, done: make(chan struct{})}
	m.job = j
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
		m.logger.Info("録画をエンコードしました", "recordedId", req.RecordedID, "duration", result.duration,
			"captions", result.captions, "subAudio", result.subAudio)
	}()
	return nil
}

// Current は今のジョブの状態を返す。ジョブがなければ false
func (m *Manager) Current() (Status, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil {
		return Status{}, false
	}
	return m.job.status, true
}

// File は終わったジョブのファイルのパスを返す
func (m *Manager) File(recordedID int64, name string) (string, bool) {
	if name != CaptionsFile && name != SubAudioFile {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil || m.job.status.RecordedID != recordedID || m.job.status.State != Done {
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
	j := m.job
	if j == nil || j.status.RecordedID != recordedID {
		m.mu.Unlock()
		return false
	}
	m.mu.Unlock()
	j.cancel()
	<-j.done
	m.mu.Lock()
	m.job = nil
	m.mu.Unlock()
	if err := os.RemoveAll(m.jobDir(recordedID)); err != nil {
		m.logger.Warn("エンコードの作業ファイルを消せませんでした", "err", err)
	}
	return true
}

// Close は動いているジョブを止める
func (m *Manager) Close() {
	m.mu.Lock()
	j := m.job
	m.mu.Unlock()
	if j != nil {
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
