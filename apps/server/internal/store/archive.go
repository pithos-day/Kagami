package store

import "strconv"

// ArchiveState は保存用の mp4 へのエンコードの状態
type ArchiveState string

const (
	ArchiveEncoding ArchiveState = "encoding"
	ArchiveDone     ArchiveState = "done"
	ArchiveFailed   ArchiveState = "failed"
)

// Archive は録画を保存用の mp4 にエンコードした記録
type Archive struct {
	State ArchiveState `json:"state"`
	// エンコードした元の TS と、EPGStation に登録した mp4 のビデオファイル ID
	TSVideoFileID      int64 `json:"tsVideoFileId"`
	EncodedVideoFileID int64 `json:"encodedVideoFileId,omitempty"`
	// 試した回数。やり直せる失敗なら上限まで試す
	Attempts int `json:"attempts"`
	// Follow は録画中に録画ファイルを追いかけてエンコードしている（いた）
	Follow bool   `json:"follow,omitempty"`
	Error  string `json:"error,omitempty"`
	// やり直しても同じ結果になる失敗（スクランブルが解除されていないなど）
	Permanent bool `json:"permanent,omitempty"`
	// 字幕のデータと副音声のファイルを残したか
	Captions bool `json:"captions,omitempty"`
	SubAudio bool `json:"subAudio,omitempty"`
	// エンコードを始めた・終えた時刻と、TS を消した時刻（Unix ミリ秒）
	StartedAt   int64 `json:"startedAt,omitempty"`
	DoneAt      int64 `json:"doneAt,omitempty"`
	TSDeletedAt int64 `json:"tsDeletedAt,omitempty"`
	// Source が ArchiveSourceRawTS なら、録画ではなく視聴したときに受信した TS から保存した（ProgramID はその番組）
	Source    string `json:"source,omitempty"`
	ProgramID int64  `json:"programId,omitempty"`
	// TS と mp4 の先頭の放送時刻（Unix ミリ秒）。録画の再生で時刻を合わせるのに使う。分からなければ 0（番組の時刻と長さから見積もる）。
	// 番組の途中から始まった録画に視聴した分を足すと、mp4 の先頭は TS より前になる
	TSStartAt      int64 `json:"tsStartAt,omitempty"`
	EncodedStartAt int64 `json:"encodedStartAt,omitempty"`
	// Gaps は mp4 の中で、受信の途切れを黒い画面と無音で埋めた区間（mp4 の先頭からの秒）
	Gaps [][2]float64 `json:"gaps,omitempty"`
}

// ArchiveSourceRawTS は、終わった番組を視聴したときに受信した TS から保存した記録
const ArchiveSourceRawTS = "rawts"

// Archive は録画のエンコードの記録を返す
func (s *Store) Archive(recordedID int64) (Archive, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.d.Archives[recKey(recordedID)]
	return a, ok
}

// SetArchive は録画のエンコードの記録を書き換える
func (s *Store) SetArchive(recordedID int64, a Archive) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Archives[recKey(recordedID)] = a
	return s.saveLocked()
}

// Archives はすべての録画のエンコードの記録（録画 ID → 記録）
func (s *Store) Archives() map[int64]Archive {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[int64]Archive, len(s.d.Archives))
	for key, a := range s.d.Archives {
		if id, err := strconv.ParseInt(key, 10, 64); err == nil {
			out[id] = a
		}
	}
	return out
}

// InitArchiveSince は、自動でエンコードする録画の範囲がまだ決まっていなければ決める。
// 初めて動かすときは、すでにある録画の TS を勝手に消さないよう、いまより後に終わる録画だけにする。
// この設定ができる前から使っていたもの（エンコードの記録がある）は、それまでどおり全部にする
func (s *Store) InitArchiveSince() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.ArchiveSince != nil {
		return nil
	}
	var since int64
	if len(s.d.Archives) == 0 {
		since = s.now().UnixMilli()
	}
	s.d.ArchiveSince = &since
	return s.saveLocked()
}

// ArchiveSince は、これより前に終わった録画は自動でエンコードしない時刻（Unix ミリ秒）。0 は全部エンコードする
func (s *Store) ArchiveSince() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.ArchiveSince == nil {
		return 0
	}
	return *s.d.ArchiveSince
}
