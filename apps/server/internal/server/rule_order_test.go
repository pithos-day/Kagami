package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// fakeRuleEPG はルールの中身（キーワード）から予約を作る EPGStation。キーワード A は番組 100、B は番組 200 に一致する。
// 本物と同じく、ルールを変えてから少し遅れて予約を作り直す（それまでは前の中身の予約のまま）
type fakeRuleEPG struct {
	mu       sync.Mutex
	rules    map[int64]string
	reserved map[int64]string // 予約を作ったときのルールの中身
	skipped  map[string]bool  // "ルール ID-番組 ID"
}

var fakePrograms = map[string]int64{"A": 100, "B": 200, "C": 300, "D": 400}

const fakeRegenerateDelay = 50 * time.Millisecond

func (f *fakeRuleEPG) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/api/recording":
		io.WriteString(w, `{"records":[{"id":9,"ruleId":3}],"total":1}`)
	case r.URL.Path == "/api/recorded":
		all := map[string]string{"1": `{"id":7,"ruleId":1}`, "2": `{"id":8,"ruleId":2}`}
		rec, ok := all[r.URL.Query().Get("ruleId")]
		if !ok {
			io.WriteString(w, `{"records":[],"total":0}`)
			return
		}
		io.WriteString(w, `{"records":[`+rec+`],"total":1}`)
	case strings.HasPrefix(r.URL.Path, "/api/rules/"):
		id, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/api/rules/"), 10, 64)
		if _, ok := f.rules[id]; !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPut {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if _, ok := body["id"]; ok {
				http.Error(w, "id は渡せない", http.StatusBadRequest)
				return
			}
			f.rules[id] = body["searchOption"].(map[string]any)["keyword"].(string)
			time.AfterFunc(fakeRegenerateDelay, func() {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.reserved[id] = f.rules[id]
			})
			return
		}
		fmt.Fprintf(w, `{"id":%d,"reservesCnt":1,"searchOption":{"keyword":%q},"reserveOption":{"enable":true}}`, id, f.rules[id])
	case r.URL.Path == "/api/reserves":
		ruleID, _ := strconv.ParseInt(r.URL.Query().Get("ruleId"), 10, 64)
		p := fakePrograms[f.reserved[ruleID]]
		skip := f.skipped[fmt.Sprintf("%d-%d", ruleID, p)]
		if r.URL.Query().Get("type") == "skip" && !skip {
			io.WriteString(w, `{"reserves":[],"total":0}`)
			return
		}
		fmt.Fprintf(w, `{"reserves":[{"id":%d,"programId":%d,"isSkip":%t}],"total":1}`, ruleID*1000+p, p, skip)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/reserves/"):
		id, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/api/reserves/"), 10, 64)
		f.skipped[fmt.Sprintf("%d-%d", id/1000, id%1000)] = true
	default:
		http.NotFound(w, r)
	}
}

// fastReskip は除外の付け直しを待つ間隔を短くする。-count で繰り返したとき、前の回の付け直しが読んでいる間に
// 書き換えないよう、1 度だけ書く
var fastReskip sync.Once

// waitFor は done が true を返すまで待つ。5 秒たっても返さなければ、failure を出して失敗にする
func waitFor(t *testing.T, failure string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal(failure)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPutRuleOrder(t *testing.T) {
	fastReskip.Do(func() { swapRetryInterval = 10 * time.Millisecond })
	fake := &fakeRuleEPG{
		rules:    map[int64]string{1: "A", 2: "B", 3: "C", 4: "D"},
		reserved: map[int64]string{1: "A", 2: "B", 3: "C", 4: "D"},
		skipped:  map[string]bool{"1-100": true},
	}
	epg := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(epg.Close)
	u, _ := url.Parse(epg.URL)
	s := newTestStore(t)
	e := &env{t: t, store: s}
	e.srv = serveTest(t, Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, s)
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	if _, err := s.CreateUser("member", "password1", store.Member); err != nil {
		t.Fatal(err)
	}
	member := e.login("member", "password1")
	_ = s.SetRuleOwner(1, "alice")
	_ = s.SetRuleFolder(2, &store.RuleFolder{Name: "ドラマ"})
	f, _ := s.CreateFolder("ドラマ")
	_ = s.SetRecordedFolder(8, f.ID)

	if code, _ := e.do(member, "PUT", "/api/kagami/rules/order", `{"ids":[2,1]}`); code != http.StatusForbidden {
		t.Fatalf("一般ユーザーは並べ替えられない: %d", code)
	}
	for _, body := range []string{`{"ids":[1,1]}`, `{"ids":[1,0]}`} {
		if code, _ := e.do(admin, "PUT", "/api/kagami/rules/order", body); code != http.StatusBadRequest {
			t.Fatalf("正しくない指定 %s: %d", body, code)
		}
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/rules/order", `{"ids":[3,2]}`); code != http.StatusConflict {
		t.Fatalf("録画中のルールは並べ替えられない: %d", code)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/rules/order", `{"ids":[5,1]}`); code != http.StatusConflict {
		t.Fatalf("ほかで消されたルール: %d", code)
	}
	fake.mu.Lock()
	if fake.rules[1] != "A" {
		t.Fatalf("失敗したら中身は変えない: %v", fake.rules)
	}
	fake.mu.Unlock()

	if code, body := e.do(admin, "PUT", "/api/kagami/rules/order", `{"ids":[2,1]}`); code != http.StatusNoContent {
		t.Fatalf("並べ替える: %d %s", code, body)
	}
	fake.mu.Lock()
	if fake.rules[1] != "B" || fake.rules[2] != "A" {
		t.Fatalf("中身を入れ替える: %v", fake.rules)
	}
	fake.mu.Unlock()

	owners := s.Owners().Rules
	_, has1 := owners["1"]
	_, has2 := owners["2"]
	if has1 || !has2 {
		t.Fatalf("作成者も入れ替える: %v", owners)
	}
	if _, ok := s.RuleFolders()["2"]; ok {
		t.Fatalf("フォルダの指定も入れ替える: %v", s.RuleFolders())
	}
	if _, ok := s.RuleFolders()["1"]; !ok {
		t.Fatalf("フォルダの指定も入れ替える: %v", s.RuleFolders())
	}
	if !s.HasRecordedFolder(7) || s.HasRecordedFolder(6) || s.RecordedFolders()["8"] != f.ID {
		t.Fatalf("これまでの録画は入れ替えたあとの指定で入れない: %v", s.RecordedFolders())
	}

	// 予約が作り直される前に続けて動かしても、除外を持ち越す
	if code, body := e.do(admin, "PUT", "/api/kagami/rules/order", `{"ids":[4,2]}`); code != http.StatusNoContent {
		t.Fatalf("続けて並べ替える: %d %s", code, body)
	}

	waitFor(t, "除外していた番組を、移った先のルールでも除外する", func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if fake.skipped["2-400"] || fake.skipped["2-100"] && fake.reserved[2] == "A" {
			t.Fatalf("ほかのルールの予約を除外した: %v", fake.skipped)
		}
		return fake.skipped["4-100"] && fake.reserved[4] == "A"
	})
	// いちばん下（ID 4 の A）をいちばん上（ID 1）へ動かすと、間のルールは 1 つずつ下がる
	if code, body := e.do(admin, "PUT", "/api/kagami/rules/order", `{"ids":[4,1,2]}`); code != http.StatusNoContent {
		t.Fatalf("離れた位置へ動かす: %d %s", code, body)
	}
	fake.mu.Lock()
	if fake.rules[1] != "A" || fake.rules[2] != "B" || fake.rules[4] != "D" {
		t.Fatalf("中身を回す: %v", fake.rules)
	}
	fake.mu.Unlock()
	if _, ok := s.RuleFolders()["2"]; !ok || len(s.RuleFolders()) != 1 {
		t.Fatalf("フォルダの指定も回す（B のフォルダは ID 2 に戻る）: %v", s.RuleFolders())
	}
	waitFor(t, "回したときも除外を持ち越す", func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return fake.skipped["1-100"] && fake.reserved[1] == "A"
	})

	// 録画中のルールも、位置が変わらなければ一緒に送ってよい
	if code, body := e.do(admin, "PUT", "/api/kagami/rules/order", `{"ids":[2,1,3,4]}`); code != http.StatusNoContent {
		t.Fatalf("録画中のルールの位置を変えない並べ替え: %d %s", code, body)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.rules[1] != "B" || fake.rules[2] != "A" || fake.rules[3] != "C" || fake.rules[4] != "D" {
		t.Fatalf("位置の変わるルールだけ書き換える: %v", fake.rules)
	}
}

func TestOrderMoves(t *testing.T) {
	got := orderMoves([]int64{7, 3, 5, 9})
	want := []ruleMoveTo{{From: 7, To: 3}, {From: 3, To: 5}, {From: 5, To: 7}}
	if !slices.Equal(got, want) {
		t.Fatalf("位置の変わるものだけ、小さい ID から順に入れる: %v", got)
	}
	if got := orderMoves([]int64{3, 5, 9}); len(got) != 0 {
		t.Fatalf("並びが同じなら何もしない: %v", got)
	}
}
