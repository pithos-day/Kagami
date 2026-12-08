package cmsignal

import (
	"compress/gzip"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// 録画から局のウォーターマークの型を覚える（手で作った型のない局のため）。
//
// 録画を解析するたびに、右上の隅のコマ（LearnFrames）を局ごとに残し、違う番組の録画が learnTitles 本そろったら
// LearnWatermark で型を作る。型ができたら残したコマは消し、それからは作り直さない（局のウォーターマークは変わらない）。
// 型ができなければコマは残し、番組が増えるたびに作り直す（古い番組から learnKeep 本までにする）。
//
// 間違った型は、型がないより悪い（CM の終わりの詰め方などが狂う）。だから条件は厳しめにしている:
//   - 同じ番組の録画は 1 本と数える（同じ番組のテロップをウォーターマークと間違えない）
//   - 短い録画（learnMinFrames 秒より短い）は使わない（どこかの数分だけでは、出たり消えたりが分からない）

const (
	// 型を作るのに要る、違う番組の録画の数
	learnTitles = 4
	// 局ごとに残す録画の数の上限
	learnKeep = 6
	// これより短い（秒・コマ）録画は型を作るのに使わない
	learnMinFrames = 600
)

// WatermarkStore は局ごとの型（手で作ったもの・覚えたもの）と、型を作るために残したコマ
type WatermarkStore struct {
	dir    string
	manual map[int64]*WatermarkTemplate
	logger *slog.Logger

	mu      sync.Mutex
	learned map[int64]*WatermarkTemplate
}

// sample は型を作るために残した、録画 1 本の右上の隅のコマ
type sample struct {
	Title  string
	Frames [][]uint8
}

// NewWatermarkStore は dir に覚えた型と残したコマを置く。manual は手で作った型（LoadWatermarks）で、覚えた型より先に使う。
// dir が空なら覚えない（手で作った型だけを使う）
func NewWatermarkStore(dir string, manual map[int64]*WatermarkTemplate, logger *slog.Logger) (*WatermarkStore, error) {
	s := &WatermarkStore{dir: dir, manual: manual, logger: logger, learned: map[int64]*WatermarkTemplate{}}
	if dir == "" {
		return s, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		network, err := strconv.ParseInt(strings.TrimSuffix(filepath.Base(f), ".json"), 10, 64)
		if err != nil {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var t WatermarkTemplate
		if err := json.Unmarshal(b, &t); err != nil || len(t.Points) == 0 {
			logger.Warn("覚えたウォーターマークの型を読めません", "file", f, "err", err)
			continue
		}
		s.learned[network] = &t
	}
	return s, nil
}

// networkOf は EPGStation のチャンネル ID の局（network_id）
func networkOf(channelID int64) int64 { return channelID / 100000 }

// terrestrial は地デジの network_id か（0x7880〜0x7FE8）。地デジは network_id が局ごとに違うが、
// BS（4）と CS（6・7）は network_id が衛星ごとに 1 つで、局を見分けられないので覚えない
func terrestrial(network int64) bool { return network >= 0x7880 && network <= 0x7FE8 }

// Template は channelID の局の型。手で作った型を先に使い、なければ覚えた型。どちらもなければ nil
func (s *WatermarkStore) Template(channelID int64) *WatermarkTemplate {
	if s == nil || channelID <= 0 {
		return nil
	}
	if t := s.manual[networkOf(channelID)]; t != nil {
		return t
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !terrestrial(networkOf(channelID)) {
		return nil
	}
	return s.learned[networkOf(channelID)]
}

// Wants は、channelID の局のためにコマを残すか（型がまだなく、覚えられるとき）
func (s *WatermarkStore) Wants(channelID int64) bool {
	return s != nil && s.dir != "" && channelID > 0 && terrestrial(networkOf(channelID)) && s.Template(channelID) == nil
}

// Add は録画 1 本の右上の隅のコマ（SampleFrames）を残し、違う番組がそろえば型を作る。型ができたら true。
// total は録画の長さ（秒・コマの数）。videoFileID は残すファイルの名前に使う
func (s *WatermarkStore) Add(channelID, videoFileID int64, title string, total int, frames [][]uint8) bool {
	key := TitleKey(title)
	if !s.Wants(channelID) || key == "" || total < learnMinFrames || len(frames) == 0 {
		return false
	}
	network := networkOf(channelID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.learned[network] != nil {
		return false
	}
	dir := filepath.Join(s.dir, strconv.FormatInt(network, 10))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.logger.Warn("ウォーターマークの型を作るためのコマを残せません", "err", err)
		return false
	}
	samples, err := s.loadSamples(dir)
	if err != nil {
		s.logger.Warn("ウォーターマークの型を作るために残したコマを読めません", "err", err)
		return false
	}
	// 同じ番組は新しい録画だけを残す
	for _, old := range samples {
		if TitleKey(old.s.Title) == key {
			_ = os.Remove(old.path)
		}
	}
	samples = slices.DeleteFunc(samples, func(o storedSample) bool { return TitleKey(o.s.Title) == key })
	path := filepath.Join(dir, strconv.FormatInt(videoFileID, 10)+".gob.gz")
	if err := writeSample(path, sample{Title: title, Frames: frames}); err != nil {
		s.logger.Warn("ウォーターマークの型を作るためのコマを残せません", "err", err)
		return false
	}
	samples = append(samples, storedSample{path: path, s: sample{Title: title, Frames: frames}, at: time.Now()})
	// 多ければ古いものから消す
	slices.SortFunc(samples, func(a, b storedSample) int { return a.at.Compare(b.at) })
	for len(samples) > learnKeep {
		_ = os.Remove(samples[0].path)
		samples = samples[1:]
	}
	if len(samples) < learnTitles {
		s.logger.Info("ウォーターマークの型を作るための録画を残しました", "network", network, "titles", len(samples), "need", learnTitles)
		return false
	}
	recordings := make([][][]uint8, len(samples))
	for i, o := range samples {
		recordings[i] = o.s.Frames
	}
	t, err := LearnWatermark(recordings)
	if err != nil {
		s.logger.Info("ウォーターマークの型はまだ作れません", "network", network, "titles", len(samples), "reason", err)
		return false
	}
	b, err := json.Marshal(t)
	if err == nil {
		err = os.WriteFile(filepath.Join(s.dir, strconv.FormatInt(network, 10)+".json"), b, 0o644)
	}
	if err != nil {
		s.logger.Warn("覚えたウォーターマークの型を残せません", "err", err)
		return false
	}
	s.learned[network] = t
	_ = os.RemoveAll(dir)
	s.logger.Info("ウォーターマークの型を覚えました", "network", network, "points", len(t.Points), "titles", len(samples))
	return true
}

type storedSample struct {
	path string
	s    sample
	at   time.Time
}

func (s *WatermarkStore) loadSamples(dir string) ([]storedSample, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.gob.gz"))
	if err != nil {
		return nil, err
	}
	var out []storedSample
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		smp, err := readSample(f)
		if err != nil {
			// 壊れたものは消す（書いている途中で止まったなど）
			s.logger.Warn("残したコマを読めないので消します", "file", f, "err", err)
			_ = os.Remove(f)
			continue
		}
		out = append(out, storedSample{path: f, s: smp, at: info.ModTime()})
	}
	return out, nil
}

func writeSample(path string, smp sample) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(f)
	err = gob.NewEncoder(zw).Encode(smp)
	err = errors.Join(err, zw.Close(), f.Close())
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func readSample(path string) (sample, error) {
	f, err := os.Open(path)
	if err != nil {
		return sample{}, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return sample{}, err
	}
	var smp sample
	if err := gob.NewDecoder(zr).Decode(&smp); err != nil {
		return sample{}, err
	}
	for _, fr := range smp.Frames {
		if len(fr) != LogoCornerW*LogoCornerH {
			return sample{}, fmt.Errorf("コマの大きさが %d", len(fr))
		}
	}
	return smp, nil
}

// TitleKey は番組名から、同じ番組かを見分けるための名前を作る。
// 括弧（[字]・【...】など）を除き、最初の区切り（空白・「・(・▽ など）までにする
// （「JNNニュース[字]」と「JNNニュース[手][字]」、「金曜ロードショー「A」」と「金曜ロードショー「B」」を同じ番組にする）
func TitleKey(title string) string {
	var b strings.Builder
	depth := 0
	for _, r := range title {
		switch r {
		case '[', '【', '［', '〔':
			depth++
			continue
		case ']', '】', '］', '〕':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 {
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	if i := strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("「『(（〈《<＜▽▼★☆◆◇#＃～~", r)
	}); i >= 0 {
		s = s[:i]
	}
	return s
}
