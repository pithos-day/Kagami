// Package mpegts は TS パケットの基本的な定数とヘッダーの読み取り。
// パケットの数え方や判定の閾値は使う側ごとに違うので、ここには置かない
package mpegts

const (
	PacketSize = 188
	SyncByte   = 0x47
	NullPID    = 0x1fff
)

// PID は TS パケットの PID
func PID(p []byte) int { return int(p[1]&0x1f)<<8 | int(p[2]) }

// Scrambled は transport_scrambling_control が 0 でない（暗号のまま）とき true
func Scrambled(p []byte) bool { return p[3]&0xc0 != 0 }

// HasTEI は transport_error_indicator が立っているとき true
func HasTEI(p []byte) bool { return p[1]&0x80 != 0 }
