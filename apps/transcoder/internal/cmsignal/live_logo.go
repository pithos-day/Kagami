package cmsignal

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ライブの局ロゴ。録画は 1 本の全体からロゴの型を作るが、ライブの巻き戻せる 3 時間には番組がいくつも入り、
// 番組ごとにロゴが違う。そこで liveLogoBlock ごとに、前後 liveLogoReach のコマから型を作る（NewLogoModel）。
// コマ（画面の上の隅）は、まとまりを解析したときにまとまりごとのファイルに残す（1 分で 1.7MB）。
//
// 実際の録画で、前後の時間のコマだけで型を作って確かめたこと（5 分ごと・前後 30 分）:
//   - 見終わったあと（前後のコマがそろったあと）は、録画の全体から作った型とほぼ同じに見分けられる
//   - 見始めてすぐは前のコマがないので、型が作れないか弱く、CM を取りこぼす（誤検出は増えない）。
//     コマが増えるたびに作り直すので、時間がたてば良くなる

const (
	// 型を作る区切りの長さと、型を作るのに使う前後の時間
	liveLogoBlock = 5 * time.Minute
	liveLogoReach = 30 * time.Minute
	// 型を作るのに要るコマの数（1 秒ごと）
	liveLogoMinFrames = 300
	// 型を作るのに使うコマの数の上限（多ければ間引く）
	liveLogoSample = 1200
	// 型を作ったときより、使えるコマがこの割合だけ増えたら作り直す
	liveLogoRegrow = 1.2
)

// blockModel は 1 つの区切りのロゴの型と、まとまりごとの度合い
type blockModel struct {
	// built は型を作ったときに使えたコマの数
	built  int
	model  *LogoModel
	scores map[int64][]float32
}

// logoJob は区切りの型を作り直すか、度合いを出していないまとまりの度合いを出す仕事
type logoJob struct {
	key   string
	block int64
}

func blockOf(ms int64) int64 { return ms / liveLogoBlock.Milliseconds() }

// frameFile はまとまりのコマを残すファイル
func (l *Live) frameFile(key string, first int64) string {
	safe := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, key)
	return filepath.Join(l.frameDir, safe, strconv.FormatInt(first, 10)+".bin")
}

const cornersBytes = 2 * LogoCornerW * LogoCornerH

func writeFrames(path string, frames []corners) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	buf := make([]byte, 0, len(frames)*cornersBytes)
	for _, f := range frames {
		buf = append(buf, f[0]...)
		buf = append(buf, f[1]...)
	}
	return os.WriteFile(path, buf, 0o644)
}

// readFrames はファイルのコマを step おきに読む
func readFrames(path string, step int) ([]corners, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []corners
	for i := int64(0); ; i += int64(step) {
		buf := make([]byte, cornersBytes)
		if _, err := f.ReadAt(buf, i*cornersBytes); err != nil {
			if err == io.EOF {
				return out, nil
			}
			return out, err
		}
		out = append(out, corners{buf[:cornersBytes/2], buf[cornersBytes/2:]})
	}
}

// windowChunks は key の、区切り block の型を作るのに使えるまとまりと、そのコマの数
func (l *Live) windowChunksLocked(key string, block int64) (map[int64]*chunkResult, int) {
	from := block*liveLogoBlock.Milliseconds() - liveLogoReach.Milliseconds()
	to := (block+1)*liveLogoBlock.Milliseconds() + liveLogoReach.Milliseconds()
	out := map[int64]*chunkResult{}
	n := 0
	for first, r := range l.results[key] {
		if r.frames > 0 && r.failedAt.IsZero() && r.frameFrom >= from && r.frameFrom < to {
			out[first] = r
			n += r.frames
		}
	}
	return out, n
}

// needLogoLocked は、区切りの型を作り直すか、度合いを出していないまとまりがあるか
func (l *Live) needLogoLocked(key string, block int64) bool {
	_, n := l.windowChunksLocked(key, block)
	bm := l.models[key][block]
	if bm == nil {
		return n >= liveLogoMinFrames
	}
	if float64(n) >= float64(bm.built)*liveLogoRegrow && n >= liveLogoMinFrames {
		return true
	}
	if bm.model == nil {
		return false
	}
	for first, r := range l.results[key] {
		if r.frames > 0 && r.failedAt.IsZero() && blockOf(r.frameFrom) == block && len(bm.scores[first]) != r.frames {
			return true
		}
	}
	return false
}

// runLogo は区切りの型を（要れば作り直して）、区切りのまとまりの度合いを出す。Run の中で動く（まとまりの解析と同時には動かない）
func (l *Live) runLogo(job logoJob) {
	l.mu.Lock()
	window, n := l.windowChunksLocked(job.key, job.block)
	bm := l.models[job.key][job.block]
	rebuild := bm == nil || float64(n) >= float64(bm.built)*liveLogoRegrow
	type chunkFile struct {
		first  int64
		frames int
		block  bool
	}
	var files []chunkFile
	for first, r := range window {
		files = append(files, chunkFile{first: first, frames: r.frames, block: blockOf(r.frameFrom) == job.block})
	}
	var model *LogoModel
	if bm != nil {
		model = bm.model
	}
	l.mu.Unlock()

	if rebuild && n >= liveLogoMinFrames {
		step := max(1, (n+liveLogoSample-1)/liveLogoSample)
		var sample []corners
		for _, f := range files {
			frames, err := readFrames(l.frameFile(job.key, f.first), step)
			if err != nil {
				continue
			}
			sample = append(sample, frames...)
		}
		model = NewLogoModel(sample)
		bm = &blockModel{built: n, model: model, scores: map[int64][]float32{}}
	} else if bm == nil {
		return
	} else {
		// 作り直さないときは、度合いを出していないまとまりだけ足す
		bm = &blockModel{built: bm.built, model: bm.model, scores: copyScores(bm.scores)}
	}
	if model != nil {
		for _, f := range files {
			if !f.block || len(bm.scores[f.first]) == f.frames {
				continue
			}
			frames, err := readFrames(l.frameFile(job.key, f.first), 1)
			if err != nil {
				continue
			}
			bm.scores[f.first] = roundScores(model.Scores(frames))
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.models[job.key] == nil {
		l.models[job.key] = map[int64]*blockModel{}
	}
	l.models[job.key][job.block] = bm
}

func copyScores(m map[int64][]float32) map[int64][]float32 {
	out := make(map[int64][]float32, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
