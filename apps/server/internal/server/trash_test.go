package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// backgroundServer は KeepTrash などと同じく、HTTP を通さずに使う Server
func backgroundServer(e *env, fake *fakeRecordedEPG) *Server {
	return &Server{cfg: Config{EPGStationURL: fake.url, Logger: slog.New(slog.DiscardHandler)}, store: e.store, client: http.DefaultClient}
}

// fakeRecordedEPG は録画だけを持つ EPGStation。保護と削除を受け付けて、受けた操作を記録する
type fakeRecordedEPG struct {
	mu      sync.Mutex
	records map[int64]map[string]any
	ops     []string
	url     *url.URL
}

func newFakeRecordedEPG() *fakeRecordedEPG {
	return &fakeRecordedEPG{records: map[int64]map[string]any{
		1: {"id": 1, "name": "ニュース", "channelId": 7, "startAt": 100, "endAt": 200, "thumbnails": []int{9}, "videoFiles": []map[string]any{{"size": 300}}},
		2: {"id": 2, "name": "ドラマ", "channelId": 7, "startAt": 300, "endAt": 400, "videoFiles": []map[string]any{{"size": 100}}},
		3: {"id": 3, "name": "録画中", "channelId": 7, "startAt": 500, "endAt": 600, "isRecording": true},
	}}
}

func (f *fakeRecordedEPG) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method != http.MethodGet {
		f.ops = append(f.ops, r.Method+" "+r.URL.Path)
	}
	if r.URL.Path == "/api/recorded" {
		ids := make([]int64, 0, len(f.records))
		for id := range f.records {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		recs := []map[string]any{}
		for _, id := range ids {
			recs = append(recs, f.records[id])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"records": recs, "total": len(recs)})
		return
	}
	id, ok := recordedPathID(strings.TrimSuffix(strings.TrimSuffix(r.URL.Path, "/protect"), "/unprotect"))
	rec, found := f.records[id]
	if !ok || !found {
		http.NotFound(w, r)
		return
	}
	switch {
	case r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(rec)
	case r.Method == http.MethodDelete:
		delete(f.records, id)
	case strings.HasSuffix(r.URL.Path, "/unprotect"):
		rec["isProtected"] = false
	case strings.HasSuffix(r.URL.Path, "/protect"):
		rec["isProtected"] = true
	}
}

func (f *fakeRecordedEPG) opsSince(n int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.ops[n:])
}

func newTrashEnv(t *testing.T) (*env, *fakeRecordedEPG, *http.Client) {
	t.Helper()
	fake := newFakeRecordedEPG()
	epg := httptest.NewServer(fake)
	t.Cleanup(epg.Close)
	s, err := store.Open(filepath.Join(t.TempDir(), "kagami.json"))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(epg.URL)
	e := &env{t: t, store: s}
	fake.url = u
	e.srv = httptest.NewServer(New(Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, s))
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	return e, fake, admin
}

func TestTrashRecorded(t *testing.T) {
	e, fake, admin := newTrashEnv(t)

	// 録画の削除はゴミ箱に入れるだけで、EPGStation では保護する
	if code, body := e.do(admin, "DELETE", "/api/epg/recorded/1", ""); code != 204 {
		t.Fatalf("ゴミ箱に入れる: %d %s", code, body)
	}
	if ops := fake.opsSince(0); strings.Join(ops, ",") != "PUT /api/recorded/1/protect" {
		t.Fatalf("消さずに保護する: %v", ops)
	}
	tr, ok := e.store.TrashedRecorded(1)
	if !ok || tr.Name != "ニュース" || tr.StartAt != 100 || tr.Size != 300 || tr.Thumbnail != 9 || tr.TrashedAt == 0 {
		t.Fatalf("番組の情報を残す: %+v", tr)
	}

	// 一覧と個別の取得からは消える
	code, body := e.do(admin, "GET", "/api/epg/recorded?isHalfWidth=true", "")
	if code != 200 || strings.Contains(body, "ニュース") || !strings.Contains(body, `"total":2`) {
		t.Fatalf("一覧から除く: %d %s", code, body)
	}
	if code, _ := e.do(admin, "GET", "/api/epg/recorded/1", ""); code != 404 {
		t.Fatalf("ゴミ箱の録画は 404: %d", code)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/trash", ""); code != 200 || !strings.Contains(body, `"name":"ニュース"`) || !strings.Contains(body, `"purgeAt"`) {
		t.Fatalf("ゴミ箱の一覧: %d %s", code, body)
	}

	// 録画中と保護した録画は断る
	if code, _ := e.do(admin, "DELETE", "/api/epg/recorded/3", ""); code != 409 {
		t.Fatalf("録画中は断る: %d", code)
	}
	fake.records[2]["isProtected"] = true
	if code, _ := e.do(admin, "DELETE", "/api/epg/recorded/2", ""); code != 409 {
		t.Fatalf("保護した録画は断る: %d", code)
	}
	fake.records[2]["isProtected"] = false

	// 元に戻すと保護を外し、一覧に戻る
	n := len(fake.opsSince(0))
	if code, body := e.do(admin, "POST", "/api/kagami/trash/1/restore", ""); code != 204 {
		t.Fatalf("元に戻す: %d %s", code, body)
	}
	if ops := fake.opsSince(n); strings.Join(ops, ",") != "PUT /api/recorded/1/unprotect" {
		t.Fatalf("保護を外す: %v", ops)
	}
	if code, _ := e.do(admin, "GET", "/api/epg/recorded/1", ""); code != 200 {
		t.Fatalf("戻した録画は見られる: %d", code)
	}

	// 今すぐ消すと、保護を外してから EPGStation で消す
	e.do(admin, "DELETE", "/api/epg/recorded/2", "")
	n = len(fake.opsSince(0))
	if code, body := e.do(admin, "DELETE", "/api/kagami/trash/2", ""); code != 204 {
		t.Fatalf("今すぐ消す: %d %s", code, body)
	}
	if ops := fake.opsSince(n); strings.Join(ops, ",") != "PUT /api/recorded/2/unprotect,DELETE /api/recorded/2" {
		t.Fatalf("保護を外して消す: %v", ops)
	}
	if e.store.IsTrashed(2) {
		t.Fatal("消したらゴミ箱の記録も消す")
	}
}

func TestTrashMemberCannotUse(t *testing.T) {
	e, _, admin := newTrashEnv(t)
	e.do(admin, "POST", "/api/users", `{"name":"家族","password":"password1"}`)
	member := e.login("家族", "password1")
	for _, req := range [][2]string{
		{"DELETE", "/api/epg/recorded/1"},
		{"GET", "/api/kagami/trash"},
		{"POST", "/api/kagami/trash/1/restore"},
		{"DELETE", "/api/kagami/trash/1"},
	} {
		if code, _ := e.do(member, req[0], req[1], ""); code != 403 {
			t.Fatalf("%s %s は管理者だけ: %d", req[0], req[1], code)
		}
	}
}

func TestPurgeExpiredTrash(t *testing.T) {
	e, fake, _ := newTrashEnv(t)
	srv := backgroundServer(e, fake)
	now := time.Now()
	old := now.Add(-trashRetention - time.Minute).UnixMilli()
	fake.records[1]["isProtected"] = true
	fake.records[2]["isProtected"] = true
	_ = e.store.TrashRecorded(1, store.Trashed{TrashedAt: old, StartAt: 100})
	// 入れたときと開始時刻が違う（別の録画）なら消さない
	_ = e.store.TrashRecorded(2, store.Trashed{TrashedAt: old, StartAt: 999})
	// 期限前のものと、時刻のない壊れた記録は消さない
	_ = e.store.TrashRecorded(3, store.Trashed{TrashedAt: now.UnixMilli(), StartAt: 500})
	_ = e.store.TrashRecorded(4, store.Trashed{StartAt: 1})

	if err := srv.purgeExpiredTrash(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if ops := fake.opsSince(0); strings.Join(ops, ",") != "PUT /api/recorded/1/unprotect,DELETE /api/recorded/1" {
		t.Fatalf("期限の過ぎた録画だけ消す: %v", ops)
	}
	if e.store.IsTrashed(1) || e.store.IsTrashed(2) || !e.store.IsTrashed(3) || !e.store.IsTrashed(4) {
		t.Fatalf("記録の残り方: %v", e.store.Trash())
	}
}

func TestStorageLimitRemovesTrashFirst(t *testing.T) {
	e, fake, _ := newTrashEnv(t)
	srv := backgroundServer(e, fake)
	// 2（新しい録画）をゴミ箱に入れる。古い 1 より先に消す
	fake.records[2]["isProtected"] = true
	_ = e.store.TrashRecorded(2, store.Trashed{TrashedAt: 1, StartAt: 300})
	_ = e.store.SetStorageLimit(store.StorageLimit{Bytes: 350, Action: store.LimitRemove})
	if err := srv.enforceStorageLimit(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if ops := fake.opsSince(0); strings.Join(ops, ",") != "PUT /api/recorded/2/unprotect,DELETE /api/recorded/2" {
		t.Fatalf("ゴミ箱の録画から消す: %v", ops)
	}
}

func TestFilterTrashedList(t *testing.T) {
	body := []byte(`{"records":[{"id":1,"name":"a"},{"id":2,"name":"b"}],"total":10}`)
	trash := map[int64]store.Trashed{2: {}, 5: {}}

	out, err := filterTrashedList(body, trash, false)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Records []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"records"`
		Total int `json:"total"`
	}
	_ = json.Unmarshal(out, &got)
	if len(got.Records) != 1 || got.Records[0].Name != "a" || got.Total != 8 {
		t.Fatalf("キーワードなしはゴミ箱の数だけ total を減らす: %s", out)
	}

	out, _ = filterTrashedList(body, trash, true)
	_ = json.Unmarshal(out, &got)
	if len(got.Records) != 1 || got.Total != 9 {
		t.Fatalf("キーワードありはこのページで除いた数だけ減らす: %s", out)
	}

	if _, err := filterTrashedList([]byte(`not json`), trash, false); err == nil {
		t.Fatal("読めない返事はエラー")
	}
}
