// Package tailbuf は外部コマンド（ffmpeg・tsreadex）の stderr の末尾だけを残すバッファ
package tailbuf

import (
	"strings"
	"sync"
)

// Buffer は書かれたうち、最後の max バイトだけを残す
type Buffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func New(max int) *Buffer { return &Buffer{max: max} }

func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = b.buf[len(b.buf)-b.max:]
	}
	return len(p), nil
}

func (b *Buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// LastLine は残っている中の最後の行（エラーの理由が出ていることが多い）
func (b *Buffer) LastLine() string {
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	return lines[len(lines)-1]
}
