package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLoginLimiter(t *testing.T) {
	var l loginLimiter
	now := time.Now()
	for i := range loginFailureMax {
		// 途中で成功しても、失敗の数は減らない
		if !l.begin("a", now) {
			t.Fatalf("%d 回目で断った", i+1)
		}
		if i < loginFailureMax-1 {
			if !l.begin("a", now) {
				t.Fatalf("%d 回失敗したあとの成功を断った", i+1)
			}
			l.succeeded("a")
		}
	}
	if l.begin("a", now.Add(loginFailureWindow-time.Second)) {
		t.Fatal("上限を超えても通した")
	}
	if !l.begin("b", now) {
		t.Fatal("ほかの端末まで断った")
	}
	if !l.begin("a", now.Add(loginFailureWindow)) {
		t.Fatal("時間がたっても断った")
	}
	if len(l.attempts) != 1 {
		t.Fatalf("期限の切れた記録が残った: %d", len(l.attempts))
	}
}

func TestLoginRefusedAfterFailures(t *testing.T) {
	e := newEnv(t)
	e.do(e.client(), "POST", "/api/auth/setup", `{"name":"admin","password":"password1"}`)
	// 同時に送っても、確かめるのは上限の回数まで
	codes := make(chan int, 2*loginFailureMax)
	for range cap(codes) {
		go func() {
			code, _ := e.do(&http.Client{}, "POST", "/api/auth/login", `{"name":"admin","password":"wrongwrong"}`)
			codes <- code
		}()
	}
	count := map[int]int{}
	for range cap(codes) {
		count[<-codes]++
	}
	if count[401] != loginFailureMax || count[429] != loginFailureMax {
		t.Fatalf("状態コードの数: %v", count)
	}
	if code, body := e.do(e.client(), "POST", "/api/auth/login", `{"name":"admin","password":"password1"}`); code != 429 {
		t.Fatalf("正しいパスワードでも断る: %d %s", code, body)
	}
}

func TestClientIP(t *testing.T) {
	for _, c := range []struct{ forwarded, remote, want string }{
		{"", "192.0.2.1:5000", "192.0.2.1"},
		{"", "[2001:db8::1]:5000", "2001:db8::1"},
		{"192.0.2.9", "172.18.0.2:5000", "192.0.2.9"},
		{"203.0.113.1, 192.0.2.9", "172.18.0.2:5000", "192.0.2.9"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("%q %q: %s", c.forwarded, c.remote, got)
		}
	}
}
