package store

import (
	"path/filepath"
	"testing"
)

func TestTV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kagami.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateTV(""); err != ErrInvalidTVName {
		t.Fatalf("名前は必要: %v", err)
	}
	tv, token, err := s.CreateTV("リビング")
	if err != nil {
		t.Fatal(err)
	}
	if tv.TokenHash == token || tv.TokenHash == "" {
		t.Fatalf("トークンはハッシュで持つ: %+v", tv)
	}
	if got, ok := s.TVByToken(token); !ok || got.ID != tv.ID {
		t.Fatalf("トークンで TV を引ける: %+v %v", got, ok)
	}
	if _, ok := s.TVByToken(""); ok {
		t.Fatal("空のトークンでは引けない")
	}
	if err := s.SetTVSettings(tv.ID, TVSettings{Volume: 101}); err == nil {
		t.Fatal("音量は 100 まで")
	}
	if err := s.SetTVState(tv.ID, TVState{Power: true, ChannelID: 5, OperatorID: "u1"}); err != nil {
		t.Fatal(err)
	}

	// 再起動しても電源とチャンネルは残る
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s2.TV(tv.ID)
	if !got.Power || got.ChannelID != 5 || got.OperatorID != "u1" || got.Settings.Volume != 50 {
		t.Fatalf("保存した状態: %+v", got)
	}
	// オフにしたらチャンネルと操作した人も消す
	if err := s2.SetTVState(tv.ID, TVState{ChannelID: 5, OperatorID: "u1"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s2.TV(tv.ID); got.Power || got.ChannelID != 0 || got.OperatorID != "" {
		t.Fatalf("オフ: %+v", got)
	}
	if err := s2.DeleteTV(tv.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s2.TVByToken(token); ok {
		t.Fatal("消した TV のトークンは使えない")
	}
	if err := s2.DeleteTV(tv.ID); err != ErrTVNotFound {
		t.Fatalf("2 回目は見つからない: %v", err)
	}
}
