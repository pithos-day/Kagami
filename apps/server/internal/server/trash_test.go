package server

import (
	"context"
	"encoding/json"
	"fmt"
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
		1: {"id": 1, "name": "ニュース", "channelId": 7, "startAt": 100, "endAt": 200, "thumbnails": []int{9}, "videoFiles": []map[string]any{{"id": 30, "size": 300}}},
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
	s := newTestStore(t)
	u, _ := url.Parse(epg.URL)
	e := &env{t: t, store: s}
	fake.url = u
	e.srv = serveTest(t, Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, s)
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
		{"POST", "/api/kagami/trash/1/restore"},
		{"DELETE", "/api/kagami/trash/1"},
	} {
		if code, _ := e.do(member, req[0], req[1], ""); code != 403 {
			t.Fatalf("%s %s は管理者だけ: %d", req[0], req[1], code)
		}
	}
	// ゴミ箱の一覧はクリップのために見られるが、録画は入らない
	e.do(admin, "DELETE", "/api/epg/recorded/1", "")
	if code, body := e.do(member, "GET", "/api/kagami/trash", ""); code != 200 || !strings.Contains(body, `"items":[]`) {
		t.Fatalf("一般ユーザーのゴミ箱の一覧に録画は入らない: %d %s", code, body)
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

// TestListRecordedWithoutTrash は、ゴミ箱の録画を除いてからページに切り出すので、
// 最後のページ以外はいつも limit 件そろい、どの録画にも届くことを確かめる
func TestListRecordedWithoutTrash(t *testing.T) {
	const n = 249
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/recorded" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		keyword := q.Get("keyword")
		var all []map[string]any
		for id := n; id >= 1; id-- {
			if keyword == "" || id%2 == 0 {
				all = append(all, map[string]any{"id": id})
			}
		}
		page := all[min(offset, len(all)):min(offset+limit, len(all))]
		_ = json.NewEncoder(w).Encode(map[string]any{"records": page, "total": len(all)})
	}))
	t.Cleanup(epg.Close)
	u, _ := url.Parse(epg.URL)
	s := newTestStore(t)
	e := &env{t: t, store: s}
	e.srv = serveTest(t, Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, s)
	t.Cleanup(e.srv.Close)
	c := e.client()
	if code, body := e.do(c, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	trashed := []int64{3, 4, 100, 248}
	for _, id := range trashed {
		_ = s.TrashRecorded(id, store.Trashed{TrashedAt: 1})
	}

	walk := func(query string, want int) {
		t.Helper()
		const limit = 24
		seen := map[int64]bool{}
		for page := 0; ; page++ {
			code, body := e.do(c, "GET", fmt.Sprintf("/api/epg/recorded?limit=%d&offset=%d%s", limit, page*limit, query), "")
			if code != 200 {
				t.Fatalf("一覧: %d %s", code, body)
			}
			var got struct {
				Records []struct {
					ID int64 `json:"id"`
				} `json:"records"`
				Total int `json:"total"`
			}
			_ = json.Unmarshal([]byte(body), &got)
			if got.Total != want {
				t.Fatalf("total %q: %d、ほしいのは %d", query, got.Total, want)
			}
			last := (page+1)*limit >= want
			if !last && len(got.Records) != limit {
				t.Fatalf("%d ページ目が %d 件（%q）", page+1, len(got.Records), query)
			}
			for _, r := range got.Records {
				if slices.Contains(trashed, r.ID) {
					t.Fatalf("ゴミ箱の録画 %d が一覧に出る", r.ID)
				}
				seen[r.ID] = true
			}
			if last {
				break
			}
		}
		if len(seen) != want {
			t.Fatalf("届いた録画 %d 件、ほしいのは %d 件（%q）", len(seen), want, query)
		}
	}
	walk("", n-len(trashed))
	// 偶数だけが当たるキーワード: 4・100・248 がゴミ箱にある
	walk("&keyword=x", n/2-3)
}

// ゴミ箱に入れたときと別の録画になっていたら消さない。消していないので、容量が空いたとも、消したとも数えない
func TestStorageLimitSkipsReplacedTrash(t *testing.T) {
	e, fake, _ := newTrashEnv(t)
	srv := backgroundServer(e, fake)
	_ = e.store.TrashRecorded(2, store.Trashed{TrashedAt: 1, StartAt: 999})
	_ = e.store.SetStorageLimit(store.StorageLimit{Bytes: 350, Action: store.LimitRemove})
	if err := srv.enforceStorageLimit(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	ops := strings.Join(fake.opsSince(0), ",")
	if strings.Contains(ops, "/api/recorded/2") {
		t.Fatalf("別の録画は消さない: %v", ops)
	}
	if !strings.Contains(ops, "DELETE /api/recorded/") {
		t.Fatalf("容量が空いていないので、ほかの録画を消す: %v", ops)
	}
	events := e.store.StorageEvents()
	if n := strings.Count(ops, "DELETE "); len(events) != n {
		t.Fatalf("消した数（%d）だけ記録する: %+v", n, events)
	}
}

// ゴミ箱の録画は、ファイルの ID で読みに来ても消えたものとして扱う（動画、プレビュー、再生）
func TestTrashedVideoFilesAreHidden(t *testing.T) {
	e, fake, admin := newTrashEnv(t)
	requests := []struct{ method, path, body string }{
		{"GET", "/api/epg/videos/30", ""},
		{"GET", "/api/epg/videos/30/duration", ""},
		{"GET", "/api/play/preview/recorded/30?position=1", ""},
		{"GET", "/api/play/preview/recorded/30/storyboard", ""},
		{"POST", "/api/play/sessions", `{"source":{"kind":"recorded","videoFileId":30},"quality":"720p"}`},
	}
	hidden := func() []string {
		var out []string
		for _, r := range requests {
			if code, body := e.do(admin, r.method, r.path, r.body); code == 404 && strings.Contains(body, "ゴミ箱") {
				out = append(out, r.path)
			}
		}
		return out
	}
	if got := hidden(); len(got) != 0 {
		t.Fatalf("ゴミ箱に入れる前は断らない: %v", got)
	}
	if code, body := e.do(admin, "DELETE", "/api/epg/recorded/1", ""); code != 204 {
		t.Fatalf("ゴミ箱に入れる: %d %s", code, body)
	}
	if got := hidden(); len(got) != len(requests) {
		t.Fatalf("ゴミ箱の録画のファイルは読めない: %v", got)
	}

	// ファイルの ID を覚える前に入れた録画も、定期的な確認で読めなくなる
	tr, _ := e.store.TrashedRecorded(1)
	tr.VideoFiles = nil
	_ = e.store.TrashRecorded(1, tr)
	if err := backgroundServer(e, fake).refreshTrashedVideoFiles(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := hidden(); len(got) != len(requests) {
		t.Fatalf("入れ直したあとも読めない: %v", got)
	}

	if err := e.store.RestoreRecorded(1); err != nil {
		t.Fatal(err)
	}
	if got := hidden(); len(got) != 0 {
		t.Fatalf("元に戻したら断らない: %v", got)
	}
}
