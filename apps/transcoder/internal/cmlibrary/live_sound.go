package cmlibrary

import (
	"encoding/binary"
	"io"
	"math"
	"slices"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmprint"
)

// ライブの変換（ffmpeg）がエンコードする前の音（media.Encoder.Args の prints）を、届いた分から指紋にする（cmprint.Stream）。
// セグメントの音をまとまりごとに何度もデコードし直さず（live_detect.go）、セグメントができるのを待たずに CM が分かる。
// 音にも時刻が付いていないが、コマと同じく変換の始まり（時刻 0）から並ぶので、コマの時刻をセグメントに合わせれば（live_frames.go）
// 音の時刻も決まる。合わせるまでの指紋は覚えておき、合わせたら照らし合わせる。
// 照らし合わせた区間（と、変換が続いている間はその先）のセグメントは、音をデコードしない

const (
	// audioBlock はまとめて読む音（0.1 秒）
	audioBlock = cmprint.SampleRate / 10
	// audioQueue は読んだ音を指紋にするまで溜めておく数。溢れたら捨てて、無音にする（ffmpeg の書き込みを止めない）
	audioQueue = 128
	// audioKeep は時刻を合わせるまで覚えておく音の指紋（秒）
	audioKeep = 60
	// audioPieceMs は照らし合わせる区間 1 つの長さ（セグメントのまとまりと同じく 1 分）
	audioPieceMs = 60_000
	// audioOverlap は、区間の切れ目をまたぐ CM のため、前の区間から足す指紋（秒）
	audioOverlap = 5
	// 0.1 秒ずつの音量がこれ（2 乗の平均、16bit で -60dBFS）より小さく、silenceMin 続いたら無音（CM の切れ目）とみなす
	silencePower = 32768 * 32768 / 1_000_000
	silenceMin   = 2 * audioBlock
	// audioSilenceKeep は時刻を合わせるまで覚えておく無音の数
	audioSilenceKeep = 64
)

type rawAudio struct {
	// n は最初のサンプルの番号（変換の始まりから）
	n   int64
	pcm []int16
}

// audioStream は変換 1 回分の音
type audioStream struct {
	print cmprint.Stream
	// next は次に届くはずのサンプルの番号
	next int64
	// hashes は from 秒目から、まだ区間に入れていない指紋（時刻はコマの番号、変換の始まりから）
	hashes []cmprint.Hash
	from   int
	piece  *audioPiece
	// silence は無音を探す。silences はまだ区間に入れていない無音（サンプルの番号）
	silence  silenceDetector
	silences [][2]int64
}

// audioPiece は変換から受け取った音で照らし合わせた区間。時刻は放送時刻（ミリ秒）
type audioPiece struct {
	from, to int64
	// hashes は前の区間の終わりを足した指紋。時刻は base（ミリ秒）からのコマ
	base   int64
	hashes []cmprint.Hash
	gen    uint64
	hits   []liveHit
	// tally は hashes の票（集めた CM の版 tallyGen の）。届いた指紋だけを数え足す。変換から受け取るところだけが使う
	tally    *cmprint.Tally
	tallyGen uint64
	// silences は無音（CM の切れ目）
	silences [][2]int64
	// open なら変換が続いていて、to の先も音を受け取る
	open bool
}

// readAudio は r の音を読んで送る。溢れた音は捨てる（番号は進める）
func (d *LiveDetector) readAudio(key string, r io.Reader) <-chan rawAudio {
	ch := make(chan rawAudio, queueSize(audioQueue, d.waitPrints))
	go func() {
		defer close(ch)
		dropped := 0
		buf := make([]byte, 2*audioBlock)
		for n := int64(0); ; n += audioBlock {
			if _, err := io.ReadFull(r, buf); err != nil {
				if dropped > 0 {
					d.logger.Warn("指紋にするのが追いつかず、ライブの音を捨てました", "key", key, "seconds", float64(dropped)*audioBlock/cmprint.SampleRate)
				}
				return
			}
			pcm := make([]int16, audioBlock)
			for i := range pcm {
				pcm[i] = int16(binary.LittleEndian.Uint16(buf[2*i:]))
			}
			if d.waitPrints {
				ch <- rawAudio{n: n, pcm: pcm}
				continue
			}
			select {
			case ch <- rawAudio{n: n, pcm: pcm}:
			default:
				dropped++
			}
		}
	}()
	return ch
}

func (d *LiveDetector) addAudio(s *frameStream, a rawAudio) {
	st := &s.audio
	var hs []cmprint.Hash
	if gap := a.n - st.next; gap > 0 {
		// 捨てた音は無音にする（時刻がずれないように）。CM の切れ目とは取り違えない
		hs = st.print.Write(make([]int16, gap))
		st.silence.reset()
	}
	if r, ok := st.silence.add(a.n, a.pcm); ok {
		d.addSilence(s, r)
	}
	hs = append(hs, st.print.Write(a.pcm)...)
	st.next = a.n + int64(len(a.pcm))
	st.hashes = append(st.hashes, hs...)
	if !s.aligned {
		// 合わせるまでは audioKeep 秒だけ覚えておく
		if from := st.print.Seconds() - audioKeep; from > st.from {
			i, _ := slices.BinarySearchFunc(st.hashes, from, func(h cmprint.Hash, sec int) int { return cmpSecond(h.T, sec) })
			st.hashes = slices.Delete(st.hashes, 0, i)
			st.from = from
		}
		return
	}
	if st.from < st.print.Seconds() {
		d.flushAudio(s)
	}
}

// addSilence は無音 r（サンプルの番号）を、受け取っている区間に入れる。時刻を合わせるまでは覚えておく
func (d *LiveDetector) addSilence(s *frameStream, r [2]int64) {
	st := &s.audio
	if !s.aligned || st.piece == nil {
		st.silences = append(st.silences, r)
		if n := len(st.silences) - audioSilenceKeep; n > 0 {
			st.silences = slices.Delete(st.silences, 0, n)
		}
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	st.piece.silences = append(st.piece.silences, sampleSpan(s.zero, r))
	d.notifyLocked()
}

// sampleSpan は変換の始まりからのサンプルの番号の区間を、放送時刻（ミリ秒）にする
func sampleSpan(zero int64, r [2]int64) [2]int64 {
	return [2]int64{zero + r[0]*1000/cmprint.SampleRate, zero + r[1]*1000/cmprint.SampleRate}
}

// silenceDetector は 0.1 秒ずつの音から、無音（CM の切れ目）を見つける
type silenceDetector struct {
	quiet, reported bool
	start           int64
}

// add は n サンプル目からの音 block を足す。無音が silenceMin 続いたときと、その無音が終わったときに、無音の区間（サンプルの番号）を返す
func (s *silenceDetector) add(n int64, block []int16) ([2]int64, bool) {
	var power float64
	for _, v := range block {
		power += float64(v) * float64(v)
	}
	if power < silencePower*float64(len(block)) {
		if !s.quiet {
			s.quiet, s.reported, s.start = true, false, n
		}
		if end := n + int64(len(block)); !s.reported && end-s.start >= silenceMin {
			s.reported = true
			return [2]int64{s.start, end}, true
		}
		return [2]int64{}, false
	}
	wasReported := s.quiet && s.reported
	s.quiet = false
	if wasReported {
		return [2]int64{s.start, n}, true
	}
	return [2]int64{}, false
}

// reset は続いている無音を忘れる（音が途切れたとき）
func (s *silenceDetector) reset() { s.quiet = false }

// cmpSecond は、コマ t が sec 秒目より前なら負
func cmpSecond(t int32, sec int) int {
	if float64(t)/cmprint.FramesPerSecond < float64(sec) {
		return -1
	}
	return 1
}

// flushAudio は指紋にし終えた秒を区間に入れて、照らし合わせ直す
func (d *LiveDetector) flushAudio(s *frameStream) {
	st := &s.audio
	upTo := st.print.Seconds()
	sec := func(n int) int64 { return s.zero + int64(n)*1000 }
	d.mu.Lock()
	p := st.piece
	if p == nil || p.base != s.zero || p.to-p.from >= audioPieceMs {
		next := &audioPiece{from: sec(st.from), base: s.zero, open: true}
		if p != nil {
			p.open = false
			i, _ := slices.BinarySearchFunc(p.hashes, st.from-audioOverlap, func(h cmprint.Hash, sec int) int { return cmpSecond(h.T, sec) })
			next.hashes = slices.Clone(p.hashes[i:])
		}
		p, st.piece = next, next
		d.directAudio[s.key] = append(d.directAudio[s.key], p)
	}
	for _, r := range st.silences {
		p.silences = append(p.silences, sampleSpan(s.zero, r))
	}
	st.silences = st.silences[:0]
	added := slices.Clone(st.hashes)
	p.hashes = append(p.hashes, added...)
	p.to = sec(upTo)
	st.hashes, st.from = st.hashes[:0], upTo
	hashes, base := p.hashes, p.base
	d.mu.Unlock()

	hits, tally, gen := d.lib.tallyLive(p.tally, p.tallyGen, hashes, added, base)
	p.tally, p.tallyGen = tally, gen

	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	for _, h := range hits {
		if !slices.ContainsFunc(p.hits, func(o liveHit) bool { return o.id == h.id && o.start == h.start }) {
			d.logger.Debug("ライブの音が集めた CM と一致しました", "key", s.key, "id", h.id, "votes", h.votes,
				"start", time.UnixMilli(h.start).Format(time.TimeOnly+".000"), "lag", time.Duration(now.UnixMilli()-h.first)*time.Millisecond)
		}
	}
	changed := !slices.EqualFunc(p.hits, hits, func(a, b liveHit) bool { return a.id == b.id && a.start == b.start })
	p.hits, p.gen = hits, gen
	if changed {
		d.notifyLocked()
	}
}

// closeAudio は変換が終わったとき、受け取っている区間を閉じる（その先のセグメントは、音をデコードする）
func (d *LiveDetector) closeAudio(s *frameStream) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := s.audio.piece; p != nil && p.open {
		p.open = false
		d.notifyLocked()
	}
}

// directAudioLocked は key の音で照らし合わせた区間のうち from より後に終わるものの、見つかった CM と照らし合わせた区間と無音
// （集めた CM が変わっていれば照らし合わせ直す）。skip はセグメントの音をデコードしない区間（変換が続いていれば、その先も）
func (d *LiveDetector) directAudioLocked(key string, from int64, gen uint64) (hits []liveHit, covered, silences, skip [][2]int64) {
	for _, p := range d.directAudio[key] {
		end := p.to
		if p.open {
			end = math.MaxInt64 / 2
		}
		skip = append(skip, [2]int64{p.from, end})
		if p.to < from {
			continue
		}
		silences = append(silences, p.silences...)
		if p.to <= p.from {
			continue
		}
		if p.gen != gen {
			p.hits, p.gen = d.lib.matchLive(p.hashes, p.base)
		}
		hits = append(hits, p.hits...)
		covered = append(covered, [2]int64{p.from, p.to})
	}
	return hits, covered, silences, mergeMs(skip)
}

func (d *LiveDetector) pruneDirectAudioLocked(cutoff int64) {
	for key, ps := range d.directAudio {
		i := 0
		for i < len(ps) && !ps[i].open && ps[i].to < cutoff {
			i++
		}
		if i == len(ps) {
			delete(d.directAudio, key)
			continue
		}
		d.directAudio[key] = ps[i:]
	}
}
