package rawts

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// packet は pid と番号を持つ TS パケットを作る（中身で区別できるようにする）
func packet(pid int, n int) []byte {
	p := make([]byte, mpegts.PacketSize)
	p[0] = mpegts.SyncByte
	p[1] = byte(pid >> 8 & 0x1f)
	p[2] = byte(pid)
	p[3] = byte(n)
	p[4] = byte(n >> 8)
	p[5] = byte(n >> 16)
	return p
}

// stream は映像（0x100）3 個ごとに音声（0x110）1 個が混ざる TS。from 番目のパケットから count 個
func stream(from, count int) [][]byte {
	var out [][]byte
	for i := from; i < from+count; i++ {
		if i%4 == 3 {
			out = append(out, packet(0x110, i))
		} else {
			out = append(out, packet(0x100, i))
		}
	}
	return out
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newStore(t *testing.T, maxBytes int64, keep time.Duration) (*Store, *clock) {
	t.Helper()
	st, err := New(t.TempDir()+"/raw", maxBytes, keep, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)}
	st.now = c.now
	return st, c
}

// feed は packets を 1 秒あたり perSecond 個の速さで書く。書き込みの区切りはパケットの境目とずらす
func feed(t *testing.T, w io.Writer, c *clock, packets [][]byte, perSecond int) {
	t.Helper()
	var all []byte
	for _, p := range packets {
		all = append(all, p...)
	}
	step := mpegts.PacketSize*perSecond/10 + 7 // 0.1 秒ぶんより少し多く
	for len(all) > 0 {
		n := min(step, len(all))
		if _, err := w.Write(all[:n]); err != nil {
			t.Fatal(err)
		}
		all = all[n:]
		c.t = c.t.Add(100 * time.Millisecond)
	}
}

func TestWritePrefixCutsBeforeRecordingHead(t *testing.T) {
	st, c := newStore(t, 0, time.Hour)
	start := c.t
	w, ok := st.Writer(1)
	if !ok {
		t.Fatal("書き始められません")
	}
	// 先頭に半端なバイトがあっても、同期バイトから書く
	if _, err := w.Write([]byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	feed(t, w, c, stream(0, 4000), 100) // 40 秒
	w.Close()

	// 録画は 2000 番目のパケット（20 秒ごろ）から。予約の録画は PSI を先に出すので、先頭には視聴にない PSI を入れる
	head := append([][]byte{packet(0x24, 99999), packet(0x1f0, 99998)}, stream(2000, 1000)...)
	var buf bytes.Buffer
	pre, err := st.WritePrefix(1, start, start.Add(25*time.Second), head, &buf)
	if err != nil {
		t.Fatal(err)
	}
	var want []byte
	for _, p := range stream(0, 2000) {
		want = append(want, p...)
	}
	if !bytes.Equal(buf.Bytes(), want) {
		t.Fatalf("切り出した TS が違います: %d バイト, 期待 %d バイト", buf.Len(), len(want))
	}
	if pre.Bytes != int64(len(want)) {
		t.Errorf("Bytes = %d", pre.Bytes)
	}
	if d := pre.Duration; d < 19*time.Second || d > 21*time.Second {
		t.Errorf("Duration = %v", d)
	}
}

func TestWritePrefixStartsFromProgramStart(t *testing.T) {
	st, c := newStore(t, 0, time.Hour)
	start := c.t
	w, _ := st.Writer(1)
	feed(t, w, c, stream(0, 4000), 100)
	w.Close()

	var buf bytes.Buffer
	// 番組は 12 秒から。チャンクの単位（5 秒）なので 10 秒のチャンクから
	pre, err := st.WritePrefix(1, start.Add(12*time.Second), start.Add(30*time.Second), stream(3000, 500), &buf)
	if err != nil {
		t.Fatal(err)
	}
	got := buf.Bytes()
	if len(got)%mpegts.PacketSize != 0 || !bytes.Equal(got[len(got)-mpegts.PacketSize:], packet(0x110, 2999)) {
		t.Fatalf("録画の先頭の直前で切れていません")
	}
	first := got[:mpegts.PacketSize]
	if n := int(first[3]) | int(first[4])<<8; n < 900 || n > 1100 {
		t.Errorf("先頭のパケットが %d 番目（10 秒ごろのはず）", n)
	}
	if !pre.Start.Equal(start.Add(10*time.Second)) && pre.Start.Sub(start) > 11*time.Second {
		t.Errorf("Start = %v", pre.Start.Sub(start))
	}
}

func TestWritePrefixNoOverlap(t *testing.T) {
	st, c := newStore(t, 0, time.Hour)
	start := c.t
	w, _ := st.Writer(1)
	feed(t, w, c, stream(0, 1000), 100)
	w.Close()
	// 受信が録画の前に途切れていた
	_, err := st.WritePrefix(1, start, start.Add(15*time.Second), stream(5000, 500), io.Discard)
	if !errors.Is(err, ErrNoOverlap) {
		t.Fatalf("err = %v", err)
	}
	// 残していないチャンネル
	_, err = st.WritePrefix(2, start, start, stream(0, 500), io.Discard)
	if !errors.Is(err, ErrNoOverlap) {
		t.Fatalf("err = %v", err)
	}
}

func TestWritePrefixReturnsReadError(t *testing.T) {
	st, c := newStore(t, 0, time.Hour)
	start := c.t
	w, _ := st.Writer(1)
	feed(t, w, c, stream(0, 2000), 100)
	w.Close()
	// 録画の先頭がある 10 秒からのチャンクを読めなくする（ディレクトリは開けるが、読むと失敗する）
	ch := st.channel(1)
	path := ch.path(ch.chunks[2].seq)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := st.WritePrefix(1, start, start.Add(12*time.Second), stream(1000, 500), io.Discard)
	if err == nil || errors.Is(err, ErrNoOverlap) {
		t.Fatalf("読めなかったことを返すはず: %v", err)
	}
}

func TestWriterOnePerChannel(t *testing.T) {
	st, _ := newStore(t, 0, time.Hour)
	w, ok := st.Writer(1)
	if !ok {
		t.Fatal("書き始められません")
	}
	if _, ok := st.Writer(1); ok {
		t.Fatal("同じチャンネルを 2 つ書いています")
	}
	if _, ok := st.Writer(2); !ok {
		t.Fatal("別のチャンネルを書けません")
	}
	w.Close()
	if _, ok := st.Writer(1); !ok {
		t.Fatal("閉じた後に書き始められません")
	}
}

func TestPrune(t *testing.T) {
	st, c := newStore(t, 0, 20*time.Second)
	w, _ := st.Writer(1)
	feed(t, w, c, stream(0, 4000), 100) // 40 秒
	w.Close()
	st.Prune()
	ch := st.channel(1)
	if got := ch.chunks[0].start; got.Before(c.t.Add(-25 * time.Second)) {
		t.Errorf("古いチャンクが残っています: %v", c.t.Sub(got))
	}

	// 合計の上限
	st.maxBytes = 1000 * mpegts.PacketSize
	st.Prune()
	var total int64
	for _, k := range ch.chunks {
		total += k.size
	}
	if total > st.maxBytes || len(ch.chunks) == 0 {
		t.Errorf("合計 %d バイト（上限 %d）、チャンク %d", total, st.maxBytes, len(ch.chunks))
	}
}

func TestPruneRemovesEmptyChannel(t *testing.T) {
	st, c := newStore(t, 0, 20*time.Second)
	w, _ := st.Writer(1)
	feed(t, w, c, stream(0, 1000), 100) // 10 秒
	w.Close()
	dir := st.channel(1).dir

	// 書いている途中なら、まだチャンクがなくても消さない
	w2, _ := st.Writer(2)
	c.t = c.t.Add(time.Minute)
	st.Prune()
	if st.channel(1) != nil {
		t.Fatal("空になったチャンネルが残っています")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("空になったチャンネルのディレクトリが残っています: %v", err)
	}
	if st.channel(2) == nil {
		t.Fatal("書いているチャンネルを消しました")
	}
	w2.Close()

	// 消えたあとに書き直したものから切り出せる
	start := c.t
	w, ok := st.Writer(1)
	if !ok {
		t.Fatal("消えたチャンネルに書き始められません")
	}
	feed(t, w, c, stream(0, 2000), 100)
	w.Close()
	var buf bytes.Buffer
	if _, err := st.WritePrefix(1, start, start.Add(12*time.Second), stream(1000, 500), &buf); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 1000*mpegts.PacketSize {
		t.Fatalf("%d バイト", buf.Len())
	}
}

func TestWritePrefixFindsHeadAfterChunkIsClosed(t *testing.T) {
	st, c := newStore(t, 0, time.Hour)
	start := c.t
	w, _ := st.Writer(1)
	feed(t, w, c, stream(0, 1200), 100) // 12 秒。10 秒からのチャンクはまだ書いている途中
	head := stream(1100, 100)
	if _, err := st.WritePrefix(1, start, c.t, head, io.Discard); !errors.Is(err, ErrNoOverlap) {
		t.Fatalf("書いている途中のチャンクは探さない: %v", err)
	}
	feed(t, w, c, stream(1200, 400), 100) // 区切られる
	var buf bytes.Buffer
	if _, err := st.WritePrefix(1, start, c.t, head, &buf); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 1100*mpegts.PacketSize {
		t.Fatalf("%d バイト", buf.Len())
	}
	w.Close()
}

func TestTeeTakesOverAtPacketBoundary(t *testing.T) {
	st, c := newStore(t, 0, time.Hour)
	start := c.t
	first := st.Tee(1)
	second := st.Tee(1)
	all := stream(0, 3000)
	var data []byte
	for _, p := range all {
		data = append(data, p...)
	}
	// 2 つの変換が同じ TS を受け取る。先の変換は 10 秒で終わる
	cut := 1000*mpegts.PacketSize + 50
	step := mpegts.PacketSize*10 + 7
	for off := 0; off < len(data); off += step {
		b := data[off:min(off+step, len(data))]
		if off < cut {
			first.Write(b)
		} else if first != nil {
			first.Close()
			first = nil
		}
		second.Write(b)
		c.t = c.t.Add(100 * time.Millisecond)
	}
	second.Close()
	if _, ok := st.Writer(1); !ok {
		t.Fatal("閉じた後に書き始められません")
	}
	// 引き継いだ後の TS の中から探せる（パケットの境目がずれていない）
	var buf bytes.Buffer
	if _, err := st.WritePrefix(1, start.Add(15*time.Second), start.Add(25*time.Second), stream(2500, 300), &buf); err != nil {
		t.Fatal(err)
	}
	if buf.Len()%mpegts.PacketSize != 0 || buf.Bytes()[0] != mpegts.SyncByte {
		t.Fatalf("パケットの境目で始まっていません")
	}
}

func TestSelectRun(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
	// run 1 は 0〜300 秒、run 2 は 400〜700 秒（間で受信が途切れた）。チャンクは 100 秒ずつ
	var chunks []chunk
	for i, start := range []int{0, 100, 200, 400, 500, 600} {
		run := int64(1)
		if start >= 400 {
			run = 2
		}
		chunks = append(chunks, chunk{seq: int64(i), run: run, start: at(start), end: at(start + 100)})
	}

	// near（550 秒）を含む run 2 のうち、from（450 秒）を含むチャンクから near+90 秒（640 秒）までを使う
	got, search, ok := selectRun(chunks, at(450), at(550))
	if !ok || len(got) != 3 || got[0].seq != 3 || got[2].seq != 5 {
		t.Fatalf("run 2 の 3 つのチャンク: %+v %v", got, ok)
	}
	// near-90 秒（460 秒）にかかるのは先頭のチャンク
	if search != 0 {
		t.Fatalf("探し始めるのは先頭のチャンク: %d", search)
	}

	// near-90 秒（610 秒）にかかるのは 3 つ目のチャンク
	if _, search, _ := selectRun(chunks, at(0), at(700)); search != 2 {
		t.Fatalf("探し始めるのは 3 つ目のチャンク: %d", search)
	}

	if _, _, ok := selectRun(chunks, at(0), at(2000)); ok {
		t.Fatal("near の前後 searchWindow にチャンクがない")
	}
}
