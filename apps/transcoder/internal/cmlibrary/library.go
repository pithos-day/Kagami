// Package cmlibrary は、録画から集めた CM 1 本ずつの音と映像の指紋と、映像。
//
// 録画を見分け方 E で解析して CM の区間を出し、無音で CM 1 本ずつに切って、音の指紋（cmprint）を作る。
// 集めた CM と指紋が一致すれば、同じ CM がまた流れたとして、流れた番組を足す。新しい CM なら、人が見て確かめられるよう
// 360p の映像と縮小画像も残す。管理者は CM か CM でないかを判定できる（server の画面から）。
//
// 置き場所（dir）:
//
//	<id>/meta.json   CM の情報（Entry）
//	<id>/print.bin   音の指紋
//	<id>/clip.mp4    映像（前後に Padding 秒の余白）
//	<id>/vprint.bin  映像の指紋（clip.mp4 から作る）
//	<id>/thumb.jpg   縮小画像
//	harvested.json   集め終えた録画（同じ録画から 2 度集めない）
//	harvested-live.json  巻き戻し用のセグメントから集め終えた番組（番組 ID ごと）
package cmlibrary

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/atomicfile"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmvprint"
)

// Verdict は人の判定
type Verdict string

const (
	Unjudged Verdict = ""
	IsCM     Verdict = "cm"
	NotCM    Verdict = "notCm"
)

func (v Verdict) valid() bool { return v == Unjudged || v == IsCM || v == NotCM }

// Origin は CM を最初に切り出した録画か、ライブの番組
type Origin struct {
	RecordedID  int64  `json:"recordedId"`
	VideoFileID int64  `json:"videoFileId"`
	ChannelID   int64  `json:"channelId"`
	ProgramName string `json:"programName"`
	// Start・End は録画ファイルの先頭からの秒（ライブなら番組の始まりからの秒）
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	// Live なら巻き戻し用のセグメント（ライブを見た区間）から切り出した。ProgramID はその番組
	Live      bool  `json:"live,omitempty"`
	ProgramID int64 `json:"programId,omitempty"`
}

// Entry は集めた CM 1 本
type Entry struct {
	ID string `json:"id"`
	// PrintVersion は指紋の作り方の版（cmprint.Version）
	PrintVersion int     `json:"printVersion"`
	Duration     float64 `json:"duration"`
	// Programs は流れた番組（番組名をまとめたもの）。同じ番組で何度流れても 1 つ
	Programs []string `json:"programs"`
	// Networks は流れた局（network_id）
	Networks []int64 `json:"networks"`
	// Airings は流れた回数。Sightings は流れたところ（「録画 ID:録画の先頭からの秒」。同じ録画を集め直しても数え直さない）
	Airings   int      `json:"airings"`
	Sightings []string `json:"sightings"`
	// FirstAiredAt・LastAiredAt は流れた放送時刻（Unix ミリ秒）
	FirstAiredAt int64   `json:"firstAiredAt"`
	LastAiredAt  int64   `json:"lastAiredAt"`
	Verdict      Verdict `json:"verdict"`
	JudgedAt     int64   `json:"judgedAt,omitempty"`
	Origin       Origin  `json:"origin"`
	// Padding は映像の前後の余白（秒）。映像がなければ HasVideo が false
	Padding   float64 `json:"padding"`
	HasVideo  bool    `json:"hasVideo"`
	CreatedAt int64   `json:"createdAt"`
}

// Harvested は録画 1 本から集めた結果
type Harvested struct {
	At int64 `json:"at"`
	// Units は切り出した CM の数、New はそのうち新しい CM の数。Skipped は集めなかった理由
	Units   int    `json:"units"`
	New     int    `json:"new"`
	Skipped string `json:"skipped,omitempty"`
}

const (
	metaFile          = "meta.json"
	printFile         = "print.bin"
	VideoFile         = "clip.mp4"
	ThumbnailFile     = "thumb.jpg"
	harvestedFile     = "harvested.json"
	liveHarvestedFile = "harvested-live.json"
)

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

type item struct {
	entry Entry
	print []cmprint.Hash
	key   uint32
	// videoPrint は映像の指紋を照らし合わせに加えた。videoPrintFailedAt は映像の指紋を作れなかったとき
	videoPrint         bool
	videoPrintFailedAt time.Time
}

// Library は集めた CM
type Library struct {
	dir    string
	logger *slog.Logger
	now    func() time.Time

	mu      sync.Mutex
	items   map[string]*item
	byKey   map[uint32]string
	nextKey uint32
	index   *cmprint.Index
	// vindex は映像の指紋（足すだけ）。videoWake は映像の指紋を作る CM が増えたことを RunVideoPrints に知らせる
	vindex    cmvprint.Index
	videoWake chan struct{}
	// gen は照らし合わせる CM が増えるたびに増やす（ライブで照らし合わせ直すため）
	gen       uint64
	harvested map[int64]Harvested
	// liveHarvested は巻き戻し用のセグメントから集め終えた番組（番組 ID ごと）
	liveHarvested map[int64]Harvested
}

// Open は dir に集めた CM を読む。dir がなければ作る
func Open(dir string, logger *slog.Logger) (*Library, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	l := &Library{dir: dir, logger: logger, now: time.Now, items: map[string]*item{}, byKey: map[uint32]string{},
		index: cmprint.NewIndex(), videoWake: make(chan struct{}, 1), harvested: map[int64]Harvested{}, liveHarvested: map[int64]Harvested{}}
	for name, v := range map[string]*map[int64]Harvested{harvestedFile: &l.harvested, liveHarvestedFile: &l.liveHarvested} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			if err := json.Unmarshal(b, v); err != nil {
				return nil, fmt.Errorf("%s を読めません: %w", name, err)
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	dirs, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if !d.IsDir() || !idPattern.MatchString(d.Name()) {
			continue
		}
		path := filepath.Join(dir, d.Name())
		// meta.json がない・空なのは、作っている途中で止まったもの（空は、前の版が電源が落ちたときに残したもの）
		if st, err := os.Stat(filepath.Join(path, metaFile)); errors.Is(err, fs.ErrNotExist) || (err == nil && st.Size() == 0) {
			logger.Info("作りかけの CM を消します", "id", d.Name())
			_ = os.RemoveAll(path)
			continue
		}
		e, p, err := readItem(path)
		if err != nil {
			logger.Warn("集めた CM を読めないので使いません", "id", d.Name(), "err", err)
			continue
		}
		l.addLocked(e, p)
	}
	return l, nil
}

func readItem(dir string) (Entry, []cmprint.Hash, error) {
	var e Entry
	b, err := os.ReadFile(filepath.Join(dir, metaFile))
	if err != nil {
		return e, nil, err
	}
	if err := json.Unmarshal(b, &e); err != nil {
		return e, nil, err
	}
	pb, err := os.ReadFile(filepath.Join(dir, printFile))
	if err != nil {
		return e, nil, err
	}
	return e, decodePrint(pb), nil
}

func encodePrint(hs []cmprint.Hash) []byte {
	b := make([]byte, 8*len(hs))
	for i, h := range hs {
		binary.LittleEndian.PutUint32(b[8*i:], h.Hash)
		binary.LittleEndian.PutUint32(b[8*i+4:], uint32(h.T))
	}
	return b
}

func decodePrint(b []byte) []cmprint.Hash {
	hs := make([]cmprint.Hash, len(b)/8)
	for i := range hs {
		hs[i] = cmprint.Hash{Hash: binary.LittleEndian.Uint32(b[8*i:]), T: int32(binary.LittleEndian.Uint32(b[8*i+4:]))}
	}
	return hs
}

// addLocked は CM を照らし合わせに加える（指紋の版が違えば加えない）
func (l *Library) addLocked(e Entry, p []cmprint.Hash) {
	it := &item{entry: e, print: p, key: l.nextKey}
	l.nextKey++
	l.items[e.ID] = it
	l.byKey[it.key] = e.ID
	if e.PrintVersion == cmprint.Version {
		l.index.Add(it.key, p)
		l.gen++
	}
	if e.HasVideo {
		l.loadVideoPrintLocked(it)
		if !it.videoPrint {
			select {
			case l.videoWake <- struct{}{}:
			default:
			}
		}
	}
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// writeJSONFile は path に v を書く（電源が落ちても書きかけを残さない）
func writeJSONFile(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, b)
}

func (l *Library) saveEntryLocked(e Entry) error {
	return writeJSONFile(filepath.Join(l.dir, e.ID, metaFile), e)
}

func (l *Library) saveHarvestedLocked() error {
	return writeJSONFile(filepath.Join(l.dir, harvestedFile), l.harvested)
}

// liveHarvestedKeep は巻き戻し用のセグメントから集め終えた番組を覚えておく間（セグメントは 3 時間で消える。
// 番組 ID はいずれ使い回されるので、ずっとは覚えない）
const liveHarvestedKeep = 24 * time.Hour

func (l *Library) saveLiveHarvestedLocked() error {
	cutoff := l.now().Add(-liveHarvestedKeep).UnixMilli()
	for id, h := range l.liveHarvested {
		if h.At < cutoff {
			delete(l.liveHarvested, id)
		}
	}
	return writeJSONFile(filepath.Join(l.dir, liveHarvestedFile), l.liveHarvested)
}

// Entries は集めた CM（新しく流れた順）
func (l *Library) Entries() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Entry, 0, len(l.items))
	for _, it := range l.items {
		e := it.entry
		e.Programs = slices.Clone(e.Programs)
		e.Networks = slices.Clone(e.Networks)
		e.Sightings = slices.Clone(e.Sightings)
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int {
		if a.LastAiredAt != b.LastAiredAt {
			if a.LastAiredAt > b.LastAiredAt {
				return -1
			}
			return 1
		}
		if a.ID < b.ID {
			return -1
		}
		return 1
	})
	return out
}

// HarvestedRecords は集め終えた録画
func (l *Library) HarvestedRecords() map[int64]Harvested {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[int64]Harvested, len(l.harvested))
	for k, v := range l.harvested {
		out[k] = v
	}
	return out
}

// HarvestedPrograms は巻き戻し用のセグメントから集め終えた番組（番組 ID ごと）
func (l *Library) HarvestedPrograms() map[int64]Harvested {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[int64]Harvested, len(l.liveHarvested))
	for k, v := range l.liveHarvested {
		out[k] = v
	}
	return out
}

// ErrNotFound は CM がないとき
var ErrNotFound = errors.New("CM が見つかりません")

// Judge は CM を人が判定する
func (l *Library) Judge(id string, v Verdict) (Entry, error) {
	if !v.valid() {
		return Entry{}, fmt.Errorf("判定は cm か notCm か空です: %q", v)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	it, ok := l.items[id]
	if !ok {
		return Entry{}, ErrNotFound
	}
	e := it.entry
	e.Verdict = v
	e.JudgedAt = 0
	if v != Unjudged {
		e.JudgedAt = l.now().UnixMilli()
	}
	if err := l.saveEntryLocked(e); err != nil {
		return Entry{}, err
	}
	it.entry = e
	return e, nil
}

// File は CM の映像か縮小画像のパス
func (l *Library) File(id, name string) (string, bool) {
	if !idPattern.MatchString(id) || (name != VideoFile && name != ThumbnailFile) {
		return "", false
	}
	l.mu.Lock()
	it, ok := l.items[id]
	l.mu.Unlock()
	if !ok || !it.entry.HasVideo {
		return "", false
	}
	return filepath.Join(l.dir, id, name), true
}
