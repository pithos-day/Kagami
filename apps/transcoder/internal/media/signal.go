package media

import (
	"io"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

const (
	// signalWindowSeconds 秒ぶんの受信状況をまとめて返す（1 秒ごとのバケットの数）
	signalWindowSeconds = 10
	// SignalWindow はまとめて返す受信状況の長さ
	SignalWindow = signalWindowSeconds * time.Second
	// minPacketsToJudge はスクランブルの判定に要るパケット数（地デジで 1 秒弱）
	minPacketsToJudge = 10000
)

// Signal は直近の受信状況。チューナーの受信が悪いと TS パケットが欠けるので、その割合で表す
type Signal struct {
	// 直近 signalWindowSeconds 秒に受け取ったパケット数と、欠け・エラーの数
	Packets int64 `json:"packets"`
	// 誤りの印（TEI）の付いたパケットも Errors に数える。ただし Mirakurun は TEI の付いたパケットを転送しないので、
	// Mirakurun から受け取った TS では連続性カウンタの飛び（欠け）として数えることになる。
	// TEI だけの数は意味のある値にならないので返さない（アンテナ設定は Mirakurun に聞く。antenna を参照）
	Errors int64 `json:"errors"`
	// 最後にデータが届いてからの秒数（受信が止まったかどうか）
	IdleSeconds float64 `json:"idleSeconds"`
	// 直近 signalWindowSeconds 秒に受け取った、スクランブルが解除されていないパケットの数
	Scrambled int64 `json:"scrambled"`
}

// Undescrambled は、受信できているのにスクランブルが解除されていないとき true。
// Mirakurun が B-CAS カードを読めないと、暗号のままの TS が届き、ffmpeg は映像を取り出せない
func (s Signal) Undescrambled() bool {
	return s.Packets >= minPacketsToJudge && s.Scrambled*2 > s.Packets
}

type signalBucket struct {
	second    int64
	packets   int64
	errors    int64
	scrambled int64
}

// SignalTotal は受信を始めてからの合計
type SignalTotal struct {
	Packets int64 `json:"packets"`
	Errors  int64 `json:"errors"`
}

// SignalMeter は通り過ぎる TS を数える。パケットの連続性カウンタの飛び、
// transport_error_indicator、同期バイトのずれをエラーとして数える
type SignalMeter struct {
	now func() time.Time

	mu      sync.Mutex
	cc      [mpegts.NullPID]int8 // PID ごとの直前の連続性カウンタ。-1 は未受信
	rest    []byte               // 前回の読み込みで余ったパケットの途中
	buckets [signalWindowSeconds]signalBucket
	last    time.Time
	total   SignalTotal
}

func NewSignalMeter() *SignalMeter {
	m := &SignalMeter{now: time.Now}
	for i := range m.cc {
		m.cc[i] = -1
	}
	return m
}

// Write は p を数える（io.Writer。io.TeeReader などで通り過ぎるデータを渡す）
func (m *SignalMeter) Write(p []byte) (int, error) {
	m.observe(p)
	return len(p), nil
}

// Reader は r から読んだデータを数えながらそのまま返す
func (m *SignalMeter) Reader(r io.Reader) io.Reader {
	return readerFunc(func(p []byte) (int, error) {
		n, err := r.Read(p)
		if n > 0 {
			m.observe(p[:n])
		}
		return n, err
	})
}

type readerFunc func(p []byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func (m *SignalMeter) observe(b []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.last = now
	bucket := m.bucketLocked(now.Unix())

	data := b
	if len(m.rest) > 0 {
		data = append(m.rest, b...)
		m.rest = nil
	}
	for len(data) >= mpegts.PacketSize {
		if data[0] != mpegts.SyncByte {
			// 同期がずれた。次の同期バイトまで飛ばす
			bucket.errors++
			m.total.Errors++
			i := 1
			for i < len(data) && data[i] != mpegts.SyncByte {
				i++
			}
			data = data[i:]
			continue
		}
		bucket.packets++
		m.total.Packets++
		// transport_scrambling_control が 0 でなければ暗号のまま
		if mpegts.Scrambled(data) {
			bucket.scrambled++
		}
		if m.packetErrorLocked(data[:mpegts.PacketSize]) {
			bucket.errors++
			m.total.Errors++
		}
		data = data[mpegts.PacketSize:]
	}
	if len(data) > 0 {
		m.rest = append([]byte(nil), data...)
	}
}

func (m *SignalMeter) packetErrorLocked(p []byte) bool {
	if mpegts.HasTEI(p) {
		return true // transport_error_indicator
	}
	pid := mpegts.PID(p)
	if pid == mpegts.NullPID {
		return false
	}
	afc := p[3] >> 4 & 0x3
	cc := int8(p[3] & 0x0f)
	// adaptation field の discontinuity_indicator が立っていれば、飛んでいてもよい
	if afc&0x2 != 0 && p[4] > 0 && p[5]&0x80 != 0 {
		m.cc[pid] = cc
		return false
	}
	if afc&0x1 == 0 {
		return false // ペイロードがないパケットはカウンタが進まない
	}
	prev := m.cc[pid]
	m.cc[pid] = cc
	if prev < 0 || cc == prev { // 初めての PID か、重複して送られたパケット
		return false
	}
	return cc != (prev+1)&0x0f
}

func (m *SignalMeter) bucketLocked(second int64) *signalBucket {
	b := &m.buckets[second%signalWindowSeconds]
	if b.second != second {
		*b = signalBucket{second: second}
	}
	return b
}

// Signal は直近の受信状況を返す
func (m *SignalMeter) Signal() Signal {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	var s Signal
	for _, b := range m.buckets {
		if now.Unix()-b.second < signalWindowSeconds {
			s.Packets += b.packets
			s.Errors += b.errors
			s.Scrambled += b.scrambled
		}
	}
	if !m.last.IsZero() {
		s.IdleSeconds = now.Sub(m.last).Seconds()
	}
	return s
}

// Total は受信を始めてからの合計
func (m *SignalMeter) Total() SignalTotal {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.total
}
