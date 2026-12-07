package rawts

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// readPiece は切り出した TS を全部読む
func readPiece(t *testing.T, p Piece) []byte {
	t.Helper()
	r, err := p.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCoverageAndHoldAcrossTwoRuns(t *testing.T) {
	st, c := newStore(t, 0, time.Hour)
	start := c.t
	// 約 20 秒受信し、10 秒あけてまた約 20 秒受信する（10 パケット/秒）
	w, _ := st.Writer(1)
	feed(t, w, c, stream(0, 200), 10)
	w.Close()
	c.t = c.t.Add(10 * time.Second)
	w, _ = st.Writer(1)
	feed(t, w, c, stream(1000, 200), 10)
	w.Close()

	cov := st.Coverage()[1]
	if len(cov) != 2 || !cov[0].Start.Equal(start) || cov[1].Start.Sub(cov[0].End) != 10*time.Second {
		t.Fatalf("残っている区間 = %v", cov)
	}

	// 番組は 1 回目の 12 秒目から 2 回目の 12 秒目まで
	from, to := start.Add(12*time.Second), cov[1].Start.Add(12*time.Second)
	held, err := st.Hold(t.Context(), 1, from, to)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if len(held.Pieces) != 2 {
		t.Fatalf("切り出した数 = %d", len(held.Pieces))
	}
	first, second := held.Pieces[0], held.Pieces[1]
	if !first.Start.Equal(from) || !first.End.Equal(cov[0].End) {
		t.Errorf("1 つめ = %v〜%v", first.Start, first.End)
	}
	if !second.Start.Equal(cov[1].Start) || !second.End.Equal(to) {
		t.Errorf("2 つめ = %v〜%v", second.Start, second.End)
	}
	// 1 つめは 12 秒目（120 番目のパケット）あたりから、受信の終わりまで
	b := readPiece(t, first)
	if len(b)%mpegts.PacketSize != 0 || int64(len(b)) != first.Size() {
		t.Fatalf("大きさ = %d（Size %d）", len(b), first.Size())
	}
	if n := len(b) / mpegts.PacketSize; n < 65 || n > 85 {
		t.Errorf("1 つめのパケットの数 = %d", n)
	}
	if !bytes.Equal(b[len(b)-mpegts.PacketSize:], stream(199, 1)[0]) {
		t.Error("1 つめが受信の終わりまでありません")
	}
	// 2 つめは受信の始めから 12 秒目あたりまで
	b = readPiece(t, second)
	if !bytes.Equal(b[:mpegts.PacketSize], stream(1000, 1)[0]) {
		t.Error("2 つめが受信の始めからではありません")
	}
	if n := len(b) / mpegts.PacketSize; n < 110 || n > 130 {
		t.Errorf("2 つめのパケットの数 = %d", n)
	}

	// 確保したチャンクは、もとが消されても読める
	c.t = c.t.Add(2 * time.Hour)
	st.Prune()
	if len(st.Coverage()) != 0 {
		t.Fatal("消えていません")
	}
	if len(readPiece(t, second)) == 0 {
		t.Error("確保したチャンクを読めません")
	}
}

func TestHoldNotCovered(t *testing.T) {
	st, c := newStore(t, 0, time.Hour)
	w, _ := st.Writer(1)
	feed(t, w, c, stream(0, 100), 10)
	w.Close()
	if _, err := st.Hold(t.Context(), 1, c.t.Add(time.Minute), c.t.Add(2*time.Minute)); err != ErrNotCovered {
		t.Errorf("err = %v", err)
	}
	if _, err := st.Hold(t.Context(), 2, c.t.Add(-time.Minute), c.t); err != ErrNotCovered {
		t.Errorf("err = %v", err)
	}
}

func TestCoverageIncludesOpenChunk(t *testing.T) {
	st, c := newStore(t, 0, time.Hour)
	start := c.t
	w, _ := st.Writer(1)
	feed(t, w, c, stream(0, 73), 10)
	cov := st.Coverage()[1]
	if len(cov) != 1 || !cov[0].End.Equal(c.t) || !cov[0].Start.Equal(start) {
		t.Errorf("書いている途中の区間 = %v", cov)
	}
	w.Close()
}
