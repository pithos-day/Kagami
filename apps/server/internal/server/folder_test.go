package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// newFolderEnv は録画とルールを持つ EPGStation を立てる。ルール 1 のキーワードは「ニュース」、ルール 2 はキーワードなし
func newFolderEnv(t *testing.T) (*env, *Server, *http.Client, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var deleted []string
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete:
			mu.Lock()
			deleted = append(deleted, r.URL.Path)
			mu.Unlock()
		case r.URL.Path == "/api/rules/1":
			io.WriteString(w, `{"id":1,"searchOption":{"keyword":"ニュース"}}`)
		case r.URL.Path == "/api/rules/2":
			io.WriteString(w, `{"id":2,"searchOption":{}}`)
		case r.URL.Path == "/api/recording":
			io.WriteString(w, `{"records":[{"id":5,"ruleId":1}],"total":1}`)
		case r.URL.Path == "/api/recorded":
			io.WriteString(w, `{"records":[{"id":5,"ruleId":1},{"id":4,"ruleId":1},{"id":3,"ruleId":2},{"id":2},{"id":1,"ruleId":9}],"total":5}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(epg.Close)
	u, _ := url.Parse(epg.URL)
	s := newTestStore(t)
	e := &env{t: t, store: s}
	cfg := Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}
	e.srv = httptest.NewServer(New(cfg, s))
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	srv := &Server{cfg: cfg, store: s, client: http.DefaultClient}
	return e, srv, admin, &deleted
}

func TestFolderAPI(t *testing.T) {
	e, _, admin, deleted := newFolderEnv(t)
	if _, err := e.store.CreateUser("member", "password1", store.Member); err != nil {
		t.Fatal(err)
	}
	member := e.login("member", "password1")

	for _, req := range [][3]string{
		{"POST", "/api/kagami/folders", `{"name":"a"}`},
		{"PUT", "/api/kagami/recorded/1/folder", `{"folderId":""}`},
		{"PUT", "/api/kagami/rules/1/folder", `{"name":""}`},
		{"GET", "/api/kagami/rule-folders", ""},
	} {
		if code, _ := e.do(member, req[0], req[1], req[2]); code != http.StatusForbidden {
			t.Fatalf("一般ユーザーは %s %s できない: %d", req[0], req[1], code)
		}
	}

	if code, body := e.do(member, "GET", "/api/kagami/folders", ""); code != 200 || !strings.Contains(body, `"folders":[]`) {
		t.Fatalf("フォルダがなくても空の一覧を返す: %d %s", code, body)
	}

	code, body := e.do(admin, "POST", "/api/kagami/folders", `{"name":"アニメ"}`)
	if code != http.StatusCreated {
		t.Fatalf("フォルダを作る: %d %s", code, body)
	}
	var f store.Folder
	_ = json.Unmarshal([]byte(body), &f)
	if code, _ := e.do(admin, "POST", "/api/kagami/folders", `{"name":"アニメ"}`); code != http.StatusConflict {
		t.Fatalf("同じ名前: %d", code)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/recorded/1/folder", `{"folderId":"`+f.ID+`"}`); code != http.StatusNoContent {
		t.Fatalf("録画をフォルダに入れる: %d", code)
	}
	_ = e.store.SetRecordedFolder(2, f.ID)
	_ = e.store.TrashRecorded(2, store.Trashed{TrashedAt: 1})
	code, body = e.do(member, "GET", "/api/kagami/folders", "")
	if code != 200 || !strings.Contains(body, `"1":"`+f.ID+`"`) || strings.Contains(body, `"2":`) {
		t.Fatalf("だれでも見られ、ゴミ箱の録画は除く: %d %s", code, body)
	}

	if code, body := e.do(admin, "PUT", "/api/kagami/rules/2/folder", `{"name":""}`); code != http.StatusBadRequest {
		t.Fatalf("キーワードのないルールは名前が要る: %d %s", code, body)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/rules/2/folder", `{"name":"その他"}`); code != http.StatusNoContent {
		t.Fatalf("名前を入れれば指定できる: %d", code)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/rules/1/folder", `{"name":""}`); code != http.StatusNoContent {
		t.Fatalf("キーワードのあるルールは名前なしで指定できる: %d", code)
	}
	if code, _ := e.do(admin, "DELETE", "/api/epg/rules/2", ""); code != 200 || len(*deleted) != 1 {
		t.Fatalf("ルールを消す: %d %v", code, *deleted)
	}
	if _, ok := e.store.RuleFolders()["2"]; ok {
		t.Fatal("消したルールのフォルダの指定も消す")
	}
}

func TestStepFolders(t *testing.T) {
	e, srv, _, _ := newFolderEnv(t)
	_ = e.store.SetRuleFolder(1, &store.RuleFolder{})
	_ = e.store.SetRuleFolder(2, &store.RuleFolder{Name: "その他"})

	// 録画中だけを見るときは、録画中の 5 だけを入れる
	if err := srv.stepFolders(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	got := e.store.RecordedFolders()
	if len(got) != 1 || got["5"] == "" {
		t.Fatalf("録画中の番組: %v", got)
	}

	// 手で出した録画（4）は入れ直さない
	_ = e.store.SetRecordedFolder(4, "")
	if err := srv.stepFolders(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	got = e.store.RecordedFolders()
	names := map[string]string{}
	for _, f := range e.store.Folders() {
		names[f.ID] = f.Name
	}
	if names[got["5"]] != "ニュース" || names[got["3"]] != "その他" || len(got) != 2 {
		t.Fatalf("キーワードと指定した名前のフォルダに入れる: %v %v", got, names)
	}

	// ルールで作ったフォルダを消しても、これまでの録画は入れ直さない
	if err := e.store.DeleteFolder(got["5"]); err != nil {
		t.Fatal(err)
	}
	if err := srv.stepFolders(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if got := e.store.RecordedFolders(); len(got) != 1 || got["3"] == "" {
		t.Fatalf("消したフォルダの録画は出したまま: %v", got)
	}
}
