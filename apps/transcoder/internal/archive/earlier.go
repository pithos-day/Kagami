package archive

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/rawts"
)

// 番組の途中で予約して録画が始まったとき、録画（と prefix.go で前に足す受信）より前にも、
// その番組を視聴して受信した TS が残っていれば、それも録画の前につなげる。
// 録画の先頭とはつながっていない受信なので、1 本の TS にはできない。終わった番組の保存（raw.go）と同じく、
// 受信ごとにエンコードし、間を黒い画面と無音で埋めて、録画の mp4 の前につなげる（-c copy）。
// 番組の開始より前の足りないところは埋めない。つなげられなければ、録画だけを保存する

// earlierDir は前の受信をエンコードする作業用のディレクトリ（ジョブのディレクトリの中）
const earlierDir = "earlier"

// earlier は録画より前の受信。Close で確保したチャンクを手放す
type earlier struct {
	held   *rawts.Held
	pieces []rawts.Piece
}

func (e *earlier) ok() bool { return e != nil && len(e.pieces) > 0 }

func (e *earlier) Close() {
	if e != nil && e.held != nil {
		_ = e.held.Close()
	}
}

// holdEarlier は番組の開始から mainStart（録画、または前に足す受信の先頭）までに受信した TS を確保する。
// 録画は何時間も続くことがあるので、古いものから消される前に、録画を追いかけ始めたときに確保しておく。
// mainStart のすぐ前まで続いている受信は、録画とつながっているかもしれないので使わない（prefix.go が扱う）
func (m *Manager) holdEarlier(ctx context.Context, req Request, mainStart time.Time) *earlier {
	if m.raw == nil || !req.Follow || mainStart.IsZero() || req.ChannelID <= 0 || req.ProgramStartAt <= 0 {
		return nil
	}
	programStart := time.UnixMilli(req.ProgramStartAt)
	if !mainStart.After(programStart.Add(minPieceLength)) {
		return nil
	}
	held, err := m.raw.Hold(ctx, req.ChannelID, programStart, mainStart)
	if err != nil {
		if !errors.Is(err, rawts.ErrNotCovered) {
			m.logger.Info("録画より前に受信した TS を確保できません", "recordedId", req.RecordedID, "err", err)
		}
		return nil
	}
	e := &earlier{held: held}
	for _, p := range held.Pieces {
		if p.End.Sub(p.Start) >= minPieceLength && !p.End.After(mainStart.Add(-gapTolerance)) {
			e.pieces = append(e.pieces, p)
		}
	}
	if !e.ok() {
		e.Close()
		return nil
	}
	m.logger.Info("録画より前に受信した TS を、録画の前につなげます", "recordedId", req.RecordedID, "pieces", len(e.pieces), "from", e.pieces[0].Start)
	return e
}

// encodeEarlier は前の受信をエンコードし、録画の mp4（mainVideo）とつなげられるものだけを返す
func (m *Manager) encodeEarlier(ctx context.Context, dir string, e *earlier, mainVideo string) ([]encodedPiece, bool, error) {
	encoded, multiAudio, err := m.encodePieces(ctx, filepath.Join(dir, earlierDir), e.pieces, func(float64) {})
	if err != nil {
		return nil, false, err
	}
	main, err := m.probeVideoParams(ctx, mainVideo)
	if err != nil {
		return nil, false, err
	}
	// 解像度などが違うと -c copy でつなげられない（つないでも再生が乱れる）ので外す
	var out []encodedPiece
	for _, p := range encoded {
		params, err := m.probeVideoParams(ctx, filepath.Join(p.dir, videoFile))
		if err != nil {
			return nil, false, err
		}
		if !params.joinable(main) {
			m.logger.Info("映像の形式が録画と違うので、この受信はつなげません", "start", p.start, "params", fmt.Sprintf("%+v", params))
			continue
		}
		out = append(out, p)
	}
	return out, multiAudio, nil
}

// joinable は同じ設定でエンコードした mp4 どうしを -c copy でつなげられるか
func (p videoParams) joinable(o videoParams) bool {
	return p.width == o.width && p.height == o.height && p.sar == o.sar && p.fps == o.fps
}

// joinEarlier は前の受信（before）と録画の mp4（main）の間を黒い画面と無音で埋めてつなげ、
// dir の video.mp4・sub.m4a・captions.json を置き換える。字幕の数と、つなげた mp4 の長さ、黒い画面の区間を返す
func (m *Manager) joinEarlier(ctx context.Context, dir string, before []encodedPiece, main encodedPiece, subAudio bool) (int, float64, [][2]float64, error) {
	out := filepath.Join(dir, earlierDir, "joined")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return 0, 0, nil, err
	}
	params, err := m.probeVideoParams(ctx, filepath.Join(main.dir, videoFile))
	if err != nil {
		return 0, 0, nil, err
	}
	n, gaps, err := m.assemble(ctx, out, append(before[:len(before):len(before)], main), params, subAudio)
	if err != nil {
		return 0, 0, nil, err
	}
	probe, err := m.probe(ctx, filepath.Join(out, videoFile))
	if err != nil {
		return 0, 0, nil, err
	}
	want := main.start.Sub(before[0].start).Seconds() + main.duration
	if !probe.video || !probe.audio || !closeDuration(probe.duration, want) {
		return 0, 0, nil, fmt.Errorf("つなげた mp4 の長さ（%.0f 秒）が見込み（%.0f 秒）と合いません", probe.duration, want)
	}
	if subAudio {
		if err := m.keepSubAudio(ctx, out, true, probe.duration); err != nil {
			return 0, 0, nil, err
		}
	}
	names := []string{videoFile, CaptionsFile}
	if subAudio {
		names = append(names, SubAudioFile)
	}
	for _, name := range names {
		if err := os.Rename(filepath.Join(out, name), filepath.Join(dir, name)); err != nil {
			return 0, 0, nil, err
		}
	}
	return n, probe.duration, gaps, nil
}
