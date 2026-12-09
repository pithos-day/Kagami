// Package datacast はライブの TS から、データ放送（BML）の表示に要るパケットだけを抜き出して配る。
//
// ブラウザの web-bml（decodeTS）が読むのは PAT・PMT・NIT・SDT・EIT・TOT・BIT・SIT・DSM-CC カルーセルと PCR だけなので、
// 映像と音声を除く（残るのはほぼカルーセルで、地上波で 1〜2 Mbps 程度）。PCR は映像の PID に載っていることが多いので、
// PCR の入ったパケットだけをアダプテーションフィールドだけのパケットにして残す
package datacast

import (
	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// 決まった PID の SI。ARIB STD-B10
const (
	patPID = 0x0000
	nitPID = 0x0010
	sdtPID = 0x0011 // SDT・BAT
	eitPID = 0x0012 // H-EIT
	totPID = 0x0014 // TOT・TDT
	bitPID = 0x0024
	sitPID = 0x001f // 録画したファイル（パーシャル TS）の SIT
)

// isDataStream はデータ放送の ES の stream_type か。0x0D がデータカルーセルとイベントメッセージ。
// 0x0B・0x0C も DSM-CC なので念のため通す
func isDataStream(streamType byte) bool {
	return streamType == 0x0b || streamType == 0x0c || streamType == 0x0d
}

// Filter は TS を受け取り、データ放送に要るパケットを emit に渡す。Write の区切りはパケットにそろっていなくてよい。
// 1 本の入力ごとに作る（途中から読み始めた入力の続きとして扱わない）
type Filter struct {
	emit Emit

	rest []byte
	out  []byte
	keep []byte

	// PAT に載った PMT の PID
	pmtPIDs map[int]bool
	// PMT に載ったデータ放送の ES の PID
	dataPIDs map[int]bool
	// PMT の PCR_PID。分からなければ -1
	pcrPID int

	sections map[int]*sectionReader
}

// Emit は抜き出したパケットを受け取る。out はすべて、keep はそのうち後からつないだ人に渡し直してよいもの
// （時刻の TOT と PCR を除く。古い時刻を渡すと、データ放送の時計が戻る）。
// 渡したスライスは呼び出しのあと使い回す
type Emit func(out, keep []byte)

// NewFilter は抜き出したパケットを emit に渡す Filter を作る
func NewFilter(emit Emit) *Filter {
	return &Filter{
		emit:     emit,
		pmtPIDs:  map[int]bool{},
		dataPIDs: map[int]bool{},
		pcrPID:   -1,
		sections: map[int]*sectionReader{},
	}
}

// Write はエラーを返さない（変換への入力の途中に挟むので、ここで止めない）
func (f *Filter) Write(b []byte) (int, error) {
	n := len(b)
	if len(f.rest) > 0 {
		need := mpegts.PacketSize - len(f.rest)
		if len(b) < need {
			f.rest = append(f.rest, b...)
			return n, nil
		}
		f.rest = append(f.rest, b[:need]...)
		f.packet(f.rest)
		f.rest = f.rest[:0]
		b = b[need:]
	}
	for len(b) >= mpegts.PacketSize {
		if b[0] != mpegts.SyncByte {
			// 同期がずれたら次の同期バイトまで読み飛ばす
			b = b[1:]
			continue
		}
		f.packet(b[:mpegts.PacketSize])
		b = b[mpegts.PacketSize:]
	}
	f.rest = append(f.rest, b...)
	if len(f.out) > 0 {
		f.emit(f.out, f.keep)
		f.out = f.out[:0]
		f.keep = f.keep[:0]
	}
	return n, nil
}

func (f *Filter) packet(p []byte) {
	if p[0] != mpegts.SyncByte || mpegts.HasTEI(p) {
		return
	}
	pid := mpegts.PID(p)
	switch {
	case pid == patPID || f.pmtPIDs[pid]:
		// 先に通してから読む（PMT が変わったパケットも、web-bml が同じ順で受け取れるように）
		f.out = append(f.out, p...)
		f.keep = append(f.keep, p...)
		f.readSections(pid, p)
	case pid == totPID:
		f.out = append(f.out, p...)
	case pid == nitPID || pid == sdtPID || pid == eitPID || pid == bitPID || pid == sitPID || f.dataPIDs[pid]:
		f.out = append(f.out, p...)
		f.keep = append(f.keep, p...)
	case pid == f.pcrPID:
		if pcr := pcrOnly(p); pcr != nil {
			f.out = append(f.out, pcr...)
		}
	}
}

func (f *Filter) readSections(pid int, p []byte) {
	if mpegts.Scrambled(p) {
		return
	}
	r := f.sections[pid]
	if r == nil {
		r = &sectionReader{}
		f.sections[pid] = r
	}
	for _, s := range r.push(p) {
		switch {
		case pid == patPID && s[0] == 0x00:
			f.readPAT(s)
		case f.pmtPIDs[pid] && s[0] == 0x02:
			f.readPMT(s)
		}
	}
}

// readPAT は PMT の PID を覚え直す。NIT（program_number 0）は除く
func (f *Filter) readPAT(s []byte) {
	pids := map[int]bool{}
	end := len(s) - 4 // CRC を除く
	for i := 8; i+4 <= end; i += 4 {
		program := int(s[i])<<8 | int(s[i+1])
		if program != 0 {
			pids[int(s[i+2]&0x1f)<<8|int(s[i+3])] = true
		}
	}
	for pid := range f.pmtPIDs {
		if !pids[pid] {
			delete(f.sections, pid)
		}
	}
	f.pmtPIDs = pids
}

// readPMT はデータ放送の ES と PCR の PID を覚え直す
func (f *Filter) readPMT(s []byte) {
	if len(s) < 16 {
		return
	}
	f.pcrPID = int(s[8]&0x1f)<<8 | int(s[9])
	infoLength := int(s[10]&0x0f)<<8 | int(s[11])
	end := len(s) - 4
	pids := map[int]bool{}
	for i := 12 + infoLength; i+5 <= end; {
		esPID := int(s[i+1]&0x1f)<<8 | int(s[i+2])
		if isDataStream(s[i]) {
			pids[esPID] = true
		}
		i += 5 + (int(s[i+3]&0x0f)<<8 | int(s[i+4]))
	}
	f.dataPIDs = pids
}

// pcrOnly は PCR の入ったパケットを、ペイロードを除いたアダプテーションフィールドだけのパケットにする。PCR がなければ nil
func pcrOnly(p []byte) []byte {
	control := p[3] >> 4 & 0x3
	if control != 2 && control != 3 {
		return nil
	}
	// adaptation_field_length が PCR まで届いていて、PCR_flag が立っている
	if p[4] < 7 || p[5]&0x10 == 0 {
		return nil
	}
	var out [mpegts.PacketSize]byte
	out[0] = mpegts.SyncByte
	out[1] = p[1] &^ 0x40 // payload_unit_start_indicator を落とす
	out[2] = p[2]
	out[3] = p[3]&^0x30 | 0x20 // アダプテーションフィールドだけ
	out[4] = mpegts.PacketSize - 5
	out[5] = p[5] & 0x90 // discontinuity_indicator と PCR_flag だけ残す
	copy(out[6:12], p[6:12])
	for i := 12; i < len(out); i++ {
		out[i] = 0xff
	}
	return out[:]
}
