package cmprint

// Stream は続けて届く音（ライブ）を、届いた分から指紋にする。
// 1 秒ずつ、その 2 秒先までの音が届いたら、その 1 秒に始まる組を作る。届いた音の全体を FromPCM にしたものと同じ指紋になる
// （前後の音を足して計算し、山を 1 秒ごとに数える区切りとコマの区切りを全体とそろえる）。
// ただし、組の相手が 2 秒先の山になりうるコマ（2 秒に 1 コマ）の組は作らない（その秒の山はまだそろっていない）
type Stream struct {
	// pcm は覚えている音。先頭は全体の base サンプル目
	pcm  []int16
	base int
	// next は次に指紋にする秒
	next int
}

const (
	// streamAlign は計算を始める音の位置の単位（サンプル）。1 秒（山を数える区切り）とコマ（hop）の両方の倍数
	streamAlign = 2 * SampleRate
	// streamTail は、秒の終わりまでの山を決めるのに要る、その先の音（山を探す近所の半分と FFT の長さ）
	streamTail = (peakT/2+1)*hop + fftSize
)

// Write は音 pcm を足し、新たに作れた指紋を返す。時刻（T）は全体の最初からのコマ
func (s *Stream) Write(pcm []int16) []Hash {
	s.pcm = append(s.pcm, pcm...)
	var out []Hash
	for s.base+len(s.pcm) >= (s.next+2)*SampleRate+streamTail {
		out = append(out, s.second()...)
	}
	return out
}

// Seconds は指紋にし終えた秒の数（この秒より前に始まる組は、もう増えない）
func (s *Stream) Seconds() int { return s.next }

// streamStart は sec 秒目を指紋にするとき計算を始める位置（サンプル）。1 秒以上前で、streamAlign の倍数
func streamStart(sec int) int { return max(0, (sec-1)*SampleRate/streamAlign*streamAlign) }

// secondFrame は sec 秒目の最初のコマ（peaks が 1 秒ごとに数える区切り）
func secondFrame(sec int) int32 { return int32((sec*SampleRate + hop - 1) / hop) }

// streamable は、t（全体の最初からのコマ）に始まる組を Stream が作るか
func streamable(t int32) bool {
	sec := int(float64(t) / FramesPerSecond)
	return t+dtMax < secondFrame(sec+2)
}

func (s *Stream) second() []Hash {
	sec := s.next
	s.next++
	from := streamStart(sec)
	window := s.pcm[from-s.base : (sec+2)*SampleRate+streamTail-s.base]
	offset := int32(from / hop)
	lo, hi := secondFrame(sec), secondFrame(sec+1)
	var out []Hash
	for _, h := range FromPCM(window) {
		if h.T += offset; h.T >= lo && h.T < hi && streamable(h.T) {
			out = append(out, h)
		}
	}
	// 次の秒の計算に要らない音は忘れる
	if keep := streamStart(s.next); keep > s.base {
		s.pcm = append(s.pcm[:0], s.pcm[keep-s.base:]...)
		s.base = keep
	}
	return out
}
