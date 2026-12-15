package cmlibrary

import (
	"cmp"
	"context"
	"io"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmvprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
	"github.com/pithos-day/kagami/apps/transcoder/internal/xmath"
)

// ライブの変換（ffmpeg）がエンコードする前の映像から分けたコマ（media.Encoder.Args の frames）を指紋にする。
// セグメントができるのを待たないので、セグメントをデコードするより平均 2 秒ほど早く CM が分かる。
// コマには時刻が付いていない（1/LiveFPS 秒ずつ並ぶだけ）。変換の始め方で、コマの先頭とセグメントの先頭は 1 秒ほどずれるので、
// 変換が書いたセグメントを 1 本デコードしたコマと並べて、何番目のコマがそのセグメントの始まりかを決める（時刻を合わせる）。
// 合わせるまでのコマは覚えておき、合わせたら指紋にする。合わせるまでと、コマを取り出さない変換（録画中のファイルからの変換）は、
// セグメントから指紋にする（live_video.go）

const (
	// frameBatch はまとめて照らし合わせるコマの数（0.5 秒）
	frameBatch = 5
	// frameQueue は読んだコマを指紋にするまで溜めておく数。溢れたら捨てる（ffmpeg の書き込みを止めない）
	frameQueue = 128
	// frameKeep は時刻を合わせるために覚えておくコマの数（1 分）
	frameKeep = 60 * cmvprint.LiveFPS
	// 変換を始めてからこの間のセグメントでは時刻を合わせない（前の変換のセグメントと取り違えない）
	frameAlignAfter = 5 * time.Second
	// 時刻を合わせ直す間隔と、合わせられなかったときにやり直す間隔
	frameRealign    = time.Minute
	frameAlignRetry = 2 * time.Second
	// 時刻を合わせるとき、並べたコマの指紋の違いの平均がこれ以下で、
	frameAlignMaxMean = 12.0
	// 3 コマ以上ずらした並べ方より、これだけはっきり小さいこと（止まった絵では決めない）
	frameAlignMargin = 15.0
	frameAlignMinGap = 3
	// 並べて比べるコマ（絵柄のあるもの）の数の下限
	frameAlignMinPairs = 8
	// 合わせ直した時刻がこれ以上ずれたら知らせる
	frameAlignNotify = 150
	// セグメントがコマで照らし合わせた区間に入っているとみなす、端のずれ（ミリ秒）
	frameCoverSlack = 200
)

// frameHash はコマの指紋。ok でなければ絵柄がない（指紋にしない）
type frameHash struct {
	hash cmvprint.Hash
	ok   bool
}

// frameStream は変換 1 回分のコマ。番号は変換の最初のコマから数える
type frameStream struct {
	key     string
	started time.Time
	// hashes は first 番目から覚えているコマ
	first  int
	hashes []frameHash
	next   int
	// done は照らし合わせたコマの次の番号
	done int
	// aligned なら、0 番目のコマの放送時刻が zero（ミリ秒）
	aligned            bool
	zero               int64
	alignedAt, triedAt time.Time
	// audio は同じ変換の音（live_sound.go）。時刻はコマに合わせた zero から決まる
	audio audioStream
}

func (s *frameStream) at(j int) int64 { return s.zero + int64(j)*1000/cmvprint.LiveFPS }

type rawFrame struct {
	n   int
	img []byte
}

// LivePrints は key の変換 1 回分のコマを frames から、音を audio から、どちらも終わるまで読み、指紋にする（media.PrintSink）
func (d *LiveDetector) LivePrints(key string, frames, audio io.Reader) {
	fch := d.readFrames(key, frames)
	ach := d.readAudio(key, audio)
	if d.video == nil {
		// 時刻を合わせられない（映像の指紋を使わない）。読み捨てる
		for range fch {
		}
		for range ach {
		}
		return
	}
	s := &frameStream{key: key, started: d.now()}
	defer d.closeAudio(s)
	for fch != nil || ach != nil {
		select {
		case f, ok := <-fch:
			if !ok {
				fch = nil
				continue
			}
			d.addFrame(s, f)
		case a, ok := <-ach:
			if !ok {
				ach = nil
				continue
			}
			d.addAudio(s, a)
		}
	}
}

// readFrames は r のコマを読んで送る。指紋にするのが追いつかなくても読み続け、溢れたコマは捨てる（ffmpeg の書き込みを止めない）
func (d *LiveDetector) readFrames(key string, r io.Reader) <-chan rawFrame {
	ch := make(chan rawFrame, queueSize(frameQueue, d.waitPrints))
	go func() {
		defer close(ch)
		dropped := 0
		for n := 0; ; n++ {
			img := make([]byte, cmvprint.FrameBytes)
			if _, err := io.ReadFull(r, img); err != nil {
				if dropped > 0 {
					d.logger.Warn("指紋にするのが追いつかず、ライブのコマを捨てました", "key", key, "frames", dropped)
				}
				return
			}
			// 捨てたコマも番号は進める（時刻がずれないように）
			if d.waitPrints {
				ch <- rawFrame{n: n, img: img}
				continue
			}
			select {
			case ch <- rawFrame{n: n, img: img}:
			default:
				dropped++
			}
		}
	}()
	return ch
}

// queueSize は読んだコマや音を溜めておく数。wait（テスト）なら溜めず、指紋にし終えるのを待つ（書く側の時計と足並みをそろえる）
func queueSize(n int, wait bool) int {
	if wait {
		return 0
	}
	return n
}

func (d *LiveDetector) addFrame(s *frameStream, f rawFrame) {
	for s.next < f.n {
		s.push(frameHash{})
	}
	h, ok := cmvprint.FromGray(f.img)
	s.push(frameHash{hash: h, ok: ok})
	d.align(s)
	if s.aligned && s.audio.from < s.audio.print.Seconds() {
		// 時刻を合わせるまで溜めておいた音
		d.flushAudio(s)
	}
	if s.aligned && s.next-s.done >= frameBatch {
		d.matchFrames(s)
	}
}

func (s *frameStream) push(h frameHash) {
	s.hashes = append(s.hashes, h)
	s.next++
	if n := len(s.hashes) - frameKeep; n > 0 {
		s.hashes = slices.Delete(s.hashes, 0, n)
		s.first += n
		s.done = max(s.done, s.first)
	}
}

// align は、まだなら（合わせてから frameRealign たったら）コマの時刻をセグメントに合わせる
func (d *LiveDetector) align(s *frameStream) {
	now := d.now()
	if (s.aligned && now.Sub(s.alignedAt) < frameRealign) || now.Sub(s.triedAt) < frameAlignRetry {
		return
	}
	s.triedAt = now
	seg, ok := d.alignSegment(s)
	if !ok {
		return
	}
	path, ok := d.win.SegmentPath(s.key, seg.Name)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveVideoTimeout)
	raw, err := d.video.SegmentsFrames(ctx, []string{path}, strconv.Itoa(cmvprint.LiveFPS))
	cancel()
	if err != nil {
		d.logger.Debug("時刻を合わせるセグメントを指紋にできません", "key", s.key, "segment", seg.Name, "err", err)
		return
	}
	var segHashes []frameHash
	for k := 0; (k+1)*cmvprint.FrameBytes <= len(raw); k++ {
		h, ok := cmvprint.FromGray(raw[k*cmvprint.FrameBytes:])
		segHashes = append(segHashes, frameHash{hash: h, ok: ok})
	}
	j, ok := alignFrames(s.hashes, segHashes)
	if !ok {
		return
	}
	zero := seg.Start.UnixMilli() - int64(s.first+j)*1000/cmvprint.LiveFPS
	switch {
	case !s.aligned:
		d.logger.Info("ライブのコマの時刻をセグメントに合わせました", "key", s.key, "segment", seg.Name,
			"behind", time.Duration(now.UnixMilli()-zero-int64(s.next)*1000/cmvprint.LiveFPS)*time.Millisecond)
	case xmath.Abs(zero-s.zero) >= frameAlignNotify:
		d.logger.Info("ライブのコマの時刻を合わせ直しました", "key", s.key, "shift", time.Duration(zero-s.zero)*time.Millisecond)
	}
	s.zero, s.aligned, s.alignedAt = zero, true, now
}

// alignSegment は時刻を合わせるのに使うセグメント（この変換が書いた、いちばん新しい 2 秒ほどのもの）
func (d *LiveDetector) alignSegment(s *frameStream) (timeshift.Segment, bool) {
	segs := d.win.Window(s.key, s.started.Add(frameAlignAfter), d.now().Add(time.Minute))
	for i := len(segs) - 1; i >= 0; i-- {
		if segs[i].Start.After(s.started.Add(frameAlignAfter)) && segs[i].Duration >= 1.5 {
			return segs[i], true
		}
	}
	return timeshift.Segment{}, false
}

// alignFrames は、seg のコマが buf の何番目から並んでいるか。はっきり 1 つに決まらなければ false
func alignFrames(buf, seg []frameHash) (int, bool) {
	if len(seg) == 0 || len(buf) < len(seg) {
		return 0, false
	}
	means := make([]float64, len(buf)-len(seg)+1)
	best, bestJ := math.Inf(1), -1
	for j := range means {
		sum, n := 0, 0
		for k, a := range seg {
			if b := buf[j+k]; a.ok && b.ok {
				sum += cmvprint.Distance(a.hash, b.hash)
				n++
			}
		}
		means[j] = math.NaN()
		if n < frameAlignMinPairs {
			continue
		}
		means[j] = float64(sum) / float64(n)
		if means[j] < best {
			best, bestJ = means[j], j
		}
	}
	if bestJ < 0 || best > frameAlignMaxMean {
		return 0, false
	}
	for j, m := range means {
		if !math.IsNaN(m) && xmath.Abs(j-bestJ) >= frameAlignMinGap && m < best+frameAlignMargin {
			return 0, false
		}
	}
	return bestJ, true
}

// matchFrames はまだ照らし合わせていないコマを、集めた CM と照らし合わせる
func (d *LiveDetector) matchFrames(s *frameStream) {
	vs := &videoSeg{from: s.at(s.done), to: s.at(s.next)}
	for j := s.done; j < s.next; j++ {
		if h := s.hashes[j-s.first]; h.ok {
			vs.queries = append(vs.queries, cmvprint.Query{Hash: h.hash, At: s.at(j)})
		}
	}
	s.done = s.next
	vi := d.lib.videoIndex()
	vs.hits, vs.upTo = d.lib.videoHits(vi.Match(vs.queries, 0)), vi.Len()
	now := d.now()
	for _, h := range vs.hits {
		d.logger.Debug("ライブのコマが集めた CM と一致しました", "key", s.key, "id", h.id, "frames", h.votes,
			"start", time.UnixMilli(h.start).Format(time.TimeOnly+".000"), "lag", time.Duration(now.UnixMilli()-h.first)*time.Millisecond)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.direct[s.key] = append(d.direct[s.key], vs)
	if len(vs.hits) > 0 {
		d.notifyLocked()
	}
}

// directCoveredLocked は key のコマで照らし合わせた区間（つながっているものをまとめる）
func (d *LiveDetector) directCoveredLocked(key string) [][2]int64 {
	var out [][2]int64
	for _, vs := range d.direct[key] {
		if n := len(out); n > 0 && vs.from <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], vs.to)
			continue
		}
		out = append(out, [2]int64{vs.from, vs.to})
	}
	return out
}

// spanCovered は a〜b が rs（並んだ区間）のどれかに入っているか（端は frameCoverSlack までずれてよい）
func spanCovered(rs [][2]int64, a, b int64) bool {
	i, _ := slices.BinarySearchFunc(rs, a, func(r [2]int64, t int64) int { return cmp.Compare(r[1], t+frameCoverSlack) })
	return i < len(rs) && rs[i][0] <= a+frameCoverSlack && b-frameCoverSlack <= rs[i][1]
}

func (d *LiveDetector) pruneDirectLocked(cutoff int64) {
	for key, segs := range d.direct {
		i := 0
		for i < len(segs) && segs[i].to < cutoff {
			i++
		}
		if i == len(segs) {
			delete(d.direct, key)
			continue
		}
		d.direct[key] = segs[i:]
	}
}
