package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

func TestHistoryAPI(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:1")
	s := newTestStore(t)
	dir := t.TempDir()
	e := &env{t: t, store: s}
	cfg := Config{EPGStationURL: u, TranscoderURL: u, HistoryDir: dir, Logger: slog.New(slog.DiscardHandler)}
	e.srv = httptest.NewServer(New(cfg, s))
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	member, err := s.CreateUser("member", "password1", store.Member)
	if err != nil {
		t.Fatal(err)
	}
	memberClient := e.login("member", "password1")

	code, body := e.do(memberClient, "POST", "/api/kagami/history",
		`{"kind":"live","channelId":1,"programId":3,"name":"ニュース","startAt":100,"endAt":200}`)
	if code != 200 {
		t.Fatalf("記録: %d %s", code, body)
	}
	var entry store.HistoryEntry
	_ = json.Unmarshal([]byte(body), &entry)

	// サムネイルは JPEG だけ
	if code, _ := e.do(memberClient, "PUT", "/api/kagami/history/"+entry.ID+"/thumbnail", "not image"); code != 400 {
		t.Fatalf("画像でなければ断る: %d", code)
	}
	var jpg bytes.Buffer
	_ = jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 32, 18)), nil)
	if code, body := e.do(memberClient, "PUT", "/api/kagami/history/"+entry.ID+"/thumbnail", jpg.String()); code != 200 {
		t.Fatalf("サムネイル: %d %s", code, body)
	}
	// ほかの人の履歴のサムネイルは見えない・書けない
	if code, _ := e.do(admin, "GET", "/api/kagami/history/"+entry.ID+"/thumbnail", ""); code != 404 {
		t.Fatalf("ほかの人のサムネイル: %d", code)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/history/"+entry.ID+"/thumbnail", jpg.String()); code != 404 {
		t.Fatalf("ほかの人の履歴に書く: %d", code)
	}
	if code, _ := e.do(memberClient, "GET", "/api/kagami/history/"+entry.ID+"/thumbnail", ""); code != 200 {
		t.Fatalf("自分のサムネイル: %d", code)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/history", ""); code != 200 || !strings.Contains(body, `"entries":[]`) {
		t.Fatalf("履歴は自分のものだけ: %d %s", code, body)
	}

	// 保持期間を変えられるのは管理者だけ
	if code, _ := e.do(memberClient, "PUT", "/api/kagami/history-settings", `{"retentionDays":0}`); code != 403 {
		t.Fatalf("一般ユーザーは変えられない: %d", code)
	}
	if code, body := e.do(admin, "PUT", "/api/kagami/history-settings", `{"retentionDays":0}`); code != 200 || !strings.Contains(body, `"retentionDays":0`) {
		t.Fatalf("無制限にする: %d %s", code, body)
	}

	// 削除したらサムネイルも消える
	thumb := filepath.Join(dir, member.ID, entry.ID+".jpg")
	if _, err := os.Stat(thumb); err != nil {
		t.Fatalf("サムネイルが保存されている: %v", err)
	}
	if code, _ := e.do(memberClient, "DELETE", "/api/kagami/history/"+entry.ID, ""); code != http.StatusNoContent {
		t.Fatalf("削除: %d", code)
	}
	if _, err := os.Stat(thumb); !os.IsNotExist(err) {
		t.Fatalf("サムネイルも消す: %v", err)
	}
}
