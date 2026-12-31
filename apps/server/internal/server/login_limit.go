package server

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ログインの総当たりを遅くする制限。同じ端末からの失敗が loginFailureMax 回になったら、
// 最初の失敗から loginFailureWindow がたつまで、正しいパスワードでも断る。
// アカウントではなく端末ごとに数えるので、ほかの人のログインを止めることはできない
const (
	loginFailureMax    = 10
	loginFailureWindow = 5 * time.Minute
)

type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string]*loginAttempts
}

type loginAttempts struct {
	// count は失敗した回数と、いま確かめている回数
	count   int
	resetAt time.Time
}

// begin は client のログインを 1 回数え、断るなら false を返す。
// パスワードを確かめる前に数えるので、同時に送っても上限を超えて試せない
func (l *loginLimiter) begin(client string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for c, a := range l.attempts {
		if !now.Before(a.resetAt) {
			delete(l.attempts, c)
		}
	}
	a := l.attempts[client]
	if a == nil {
		if l.attempts == nil {
			l.attempts = map[string]*loginAttempts{}
		}
		a = &loginAttempts{resetAt: now.Add(loginFailureWindow)}
		l.attempts[client] = a
	}
	if a.count >= loginFailureMax {
		return false
	}
	a.count++
	return true
}

// succeeded は成功した 1 回を数えなかったことにする。
// 自分のアカウントでログインすれば続けられる、とならないよう、それまでの失敗は残す
func (l *loginLimiter) succeeded(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.attempts[client]; a != nil && a.count > 0 {
		a.count--
	}
}

// clientIP は接続してきた端末の IP アドレス。server に直接つなげるのは proxy だけで、
// proxy（Caddy）は端末が送った X-Forwarded-For を捨てて、つないできた相手のアドレスを入れる
func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		return strings.TrimSpace(forwarded[strings.LastIndex(forwarded, ",")+1:])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
