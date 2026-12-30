package store

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestPushSubscriptions(t *testing.T) {
	s, path := open(t)
	a, _ := s.Setup("admin", "password1")
	b, _ := s.CreateUser("family", "password1", Member)
	tokenA, _ := s.CreateSession(a.ID, time.Hour)
	tokenB, _ := s.CreateSession(b.ID, time.Hour)
	set := func(user, endpoint, token string) {
		t.Helper()
		if err := s.SetPushSubscription(PushSubscription{UserID: user, Endpoint: endpoint}, token); err != nil {
			t.Fatal(err)
		}
	}
	endpoints := func(user string) (list []string) {
		for _, p := range s.PushSubscriptions(user) {
			list = append(list, p.Endpoint)
		}
		return list
	}

	set(a.ID, "phone", tokenA)
	set(a.ID, "phone", tokenA)
	set(a.ID, "shared", tokenA)
	if got := endpoints(a.ID); !slices.Equal(got, []string{"phone", "shared"}) {
		t.Fatalf("同じ端末は 1 つだけ: %v", got)
	}
	// 同じ端末で別の人が受け取るようにしたら、前の人には送らない
	set(b.ID, "shared", tokenB)
	if got := endpoints(a.ID); !slices.Equal(got, []string{"phone"}) {
		t.Fatalf("前の人の分は消す: %v", got)
	}
	// ログアウトした端末には送らない
	if err := s.DeleteSession(tokenB); err != nil || len(endpoints(b.ID)) != 0 || len(endpoints(a.ID)) != 1 {
		t.Fatalf("ログアウトした端末だけ消す: %v %v %v", err, endpoints(b.ID), endpoints(a.ID))
	}
	// 期限切れの掃除では消さない（開いていなくても通知は受け取る）
	s.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, err := s.CreateSession(a.ID, time.Hour); err != nil || len(endpoints(a.ID)) != 1 {
		t.Fatalf("ログインの期限が切れても残す: %v", endpoints(a.ID))
	}
	reopened, err := Open(path)
	if err != nil || len(reopened.PushSubscriptions(a.ID)) != 1 {
		t.Fatalf("保存する: %v", err)
	}
	// パスワードを変えたら、ほかの端末のログインと一緒に消す
	if err := s.SetPassword(a.ID, "password2"); err != nil || len(endpoints(a.ID)) != 0 {
		t.Fatalf("パスワードを変えたら消す: %v", endpoints(a.ID))
	}
	for i := range maxPushPerUser + 2 {
		set(a.ID, fmt.Sprint(i), tokenA)
	}
	if got := endpoints(a.ID); len(got) != maxPushPerUser || got[0] != "2" {
		t.Fatalf("多すぎたら古いものから消す: %v", got)
	}
	set(b.ID, "tablet", tokenB)
	if err := s.DeleteUser(b.ID); err != nil || len(endpoints(b.ID)) != 0 {
		t.Fatalf("消したユーザーの端末: %v", endpoints(b.ID))
	}
}

func TestMarkNotified(t *testing.T) {
	s, _ := open(t)
	if got, _ := s.MarkNotified("a", "b"); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("初めて: %v", got)
	}
	if got, _ := s.MarkNotified("b", "c"); !slices.Equal(got, []string{"c"}) {
		t.Fatalf("知らせていないものだけ: %v", got)
	}
	if err := s.ForgetNotified("a"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.MarkNotified("a"); len(got) != 1 {
		t.Fatalf("忘れたらまた知らせる: %v", got)
	}
	s.now = func() time.Time { return time.Now().Add(notifiedKeep + time.Hour) }
	s.MarkNotified("d")
	if len(s.d.Push.Notified) != 1 {
		t.Fatalf("古い記録は消す: %v", s.d.Push.Notified)
	}
}
