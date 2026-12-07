package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// fakeClipTranscoder は transcoder の /clips/* の代わり。作ったクリップの依頼を覚えておく
type fakeClipTranscoder struct {
	mu      sync.Mutex
	jobs    []clipJob
	deleted []string
	// fail なら作るのに失敗する
	fail string
}

func (f *fakeClipTranscoder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rest, _ := strings.CutPrefix(r.URL.Path, "/clips/")
	id, file, _ := strings.Cut(rest, "/")
	switch {
	case r.Method == "POST" && file == "":
		var job clipJob
		_ = json.NewDecoder(r.Body).Decode(&job)
		f.jobs = append(f.jobs, job)
		if f.fail != "" {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprintf(w, `{"error":%q}`, f.fail)
			return
		}
		io.WriteString(w, `{"duration":30.02,"size":12}`)
	case r.Method == "GET" && file == "clip.mp4":
		io.WriteString(w, "mp4:"+id)
	case r.Method == "GET" && file == "thumb.jpg":
		io.WriteString(w, "jpg:"+id)
	case r.Method == "DELETE":
		f.deleted = append(f.deleted, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func newClipEnv(t *testing.T) (*env, *fakeClipTranscoder, *http.Client, *http.Client, *http.Client, string) {
	t.Helper()
	fake := &fakeClipTranscoder{}
	tr := httptest.NewServer(fake)
	t.Cleanup(tr.Close)
	recorded := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/recorded/3" {
			io.WriteString(w, `{"id":3,"name":"録画の番組","channelId":7,"startAt":1000000,"endAt":2800000,"videoFiles":[{"id":30,"type":"ts"},{"id":31,"type":"encoded"}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(recorded.Close)
	s := newTestStore(t)
	trURL, _ := url.Parse(tr.URL)
	epgURL, _ := url.Parse(recorded.URL)
	dir := t.TempDir()
	e := &env{t: t, store: s}
	e.srv = httptest.NewServer(New(Config{
		EPGStationURL: epgURL, TranscoderURL: trURL, ClipsDir: filepath.Join(dir, "clips"),
		CommentsDir: filepath.Join(dir, "comments"), Logger: slog.New(slog.DiscardHandler),
	}, s))
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	e.do(admin, "POST", "/api/users", `{"name":"家族","password":"password1"}`)
	e.do(admin, "POST", "/api/users", `{"name":"友だち","password":"password1"}`)
	return e, fake, admin, e.login("家族", "password1"), e.login("友だち", "password1"), filepath.Join(dir, "clips")
}

// waitClip はクリップが作り終わるまで待つ
func waitClip(t *testing.T, s *store.Store, id string) store.Clip {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, ok := s.Clip(id)
		if ok && c.State != store.ClipEncoding {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatalf("クリップができない: %+v", c)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func liveClipBody(title string, from, to int64) string {
	return fmt.Sprintf(`{"title":%q,"source":"live","channelId":5,"quality":"1080p","audio":"main","from":%d,"to":%d,"programName":"ニュース"}`, title, from, to)
}

func TestClipLifecycle(t *testing.T) {
	e, fake, admin, member, other, dir := newClipEnv(t)
	now := time.Now().UnixMilli()

	code, body := e.do(member, "POST", "/api/kagami/clips", liveClipBody("  いい場面  ", now-60_000, now-30_000))
	if code != 202 {
		t.Fatalf("クリップを作る: %d %s", code, body)
	}
	var created struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		State string `json:"state"`
	}
	_ = json.Unmarshal([]byte(body), &created)
	if created.Title != "いい場面" || created.State != "encoding" {
		t.Fatalf("前後の空白を落として、作っている途中で返す: %s", body)
	}
	c := waitClip(t, e.store, created.ID)
	if c.State != store.ClipReady || c.Duration != 30.02 || c.Size != 12 || c.ProgramName != "ニュース" || c.ChannelID != 5 {
		t.Fatalf("できたクリップ: %+v", c)
	}
	fake.mu.Lock()
	job, deleted := fake.jobs[0], fake.deleted
	fake.mu.Unlock()
	if job.Source != "live" || job.Quality != "1080p" || job.From != now-60_000 || job.To != now-30_000 {
		t.Fatalf("transcoder への依頼: %+v", job)
	}
	if len(deleted) != 1 || deleted[0] != created.ID {
		t.Fatalf("取ってきたら transcoder の作業場所を消す: %v", deleted)
	}

	// ほかのユーザーも見られて、お気に入りにできる
	if code, body := e.do(other, "GET", "/api/kagami/clips/"+created.ID+"/video", ""); code != 200 || body != "mp4:"+created.ID {
		t.Fatalf("mp4: %d %s", code, body)
	}
	if code, _ := e.do(other, "PUT", "/api/kagami/clips/"+created.ID+"/favorite", ""); code != 204 {
		t.Fatalf("お気に入り: %d", code)
	}
	if code, body := e.do(other, "GET", "/api/kagami/clips", ""); code != 200 || !strings.Contains(body, `"favorites":1,"favorite":true`) {
		t.Fatalf("一覧のお気に入り: %d %s", code, body)
	}
	if _, body := e.do(member, "GET", "/api/kagami/clips", ""); !strings.Contains(body, `"favorites":1,"favorite":false`) || strings.Contains(body, e.store.Users()[2].ID) {
		t.Fatalf("お気に入りにした人の ID は出さない: %s", body)
	}

	// タイトルの変更とゴミ箱は、作った人と管理者だけ
	if code, _ := e.do(other, "PATCH", "/api/kagami/clips/"+created.ID, `{"title":"x"}`); code != 403 {
		t.Fatalf("ほかの人はタイトルを変えられない: %d", code)
	}
	if code, _ := e.do(other, "DELETE", "/api/kagami/clips/"+created.ID, ""); code != 403 {
		t.Fatalf("ほかの人はゴミ箱に入れられない: %d", code)
	}
	if code, body := e.do(member, "PATCH", "/api/kagami/clips/"+created.ID, `{"title":"名場面"}`); code != 200 || !strings.Contains(body, `"title":"名場面"`) {
		t.Fatalf("タイトルを変える: %d %s", code, body)
	}
	if code, _ := e.do(member, "PATCH", "/api/kagami/clips/"+created.ID, `{"title":"   "}`); code != 400 {
		t.Fatalf("空のタイトル: %d", code)
	}

	if code, _ := e.do(member, "DELETE", "/api/kagami/clips/"+created.ID, ""); code != 204 {
		t.Fatalf("ゴミ箱に入れる: %d", code)
	}
	if _, body := e.do(other, "GET", "/api/kagami/clips", ""); strings.Contains(body, created.ID) {
		t.Fatalf("ゴミ箱のクリップは一覧に出さない: %s", body)
	}
	if code, _ := e.do(other, "GET", "/api/kagami/clips/"+created.ID+"/video", ""); code != 404 {
		t.Fatalf("ゴミ箱のクリップはほかの人には見えない: %d", code)
	}
	if _, body := e.do(other, "GET", "/api/kagami/trash", ""); strings.Contains(body, created.ID) {
		t.Fatalf("ほかの人のゴミ箱には出さない: %s", body)
	}
	for _, c := range []*http.Client{member, admin} {
		if _, body := e.do(c, "GET", "/api/kagami/trash", ""); !strings.Contains(body, created.ID) || !strings.Contains(body, `"purgeAt"`) {
			t.Fatalf("作った人と管理者のゴミ箱に出す: %s", body)
		}
	}
	if code, _ := e.do(other, "POST", "/api/kagami/trash/clips/"+created.ID+"/restore", ""); code != 403 {
		t.Fatalf("ほかの人は元に戻せない: %d", code)
	}
	if code, _ := e.do(member, "POST", "/api/kagami/trash/clips/"+created.ID+"/restore", ""); code != 204 {
		t.Fatalf("元に戻す: %d", code)
	}
	if _, body := e.do(other, "GET", "/api/kagami/clips", ""); !strings.Contains(body, created.ID) {
		t.Fatalf("戻したら一覧に出す: %s", body)
	}

	// 管理者は人のクリップも消せる。完全に削除するとファイルも消える
	e.do(admin, "DELETE", "/api/kagami/clips/"+created.ID, "")
	if code, _ := e.do(admin, "DELETE", "/api/kagami/trash/clips/"+created.ID, ""); code != 204 {
		t.Fatalf("完全に削除する: %d", code)
	}
	if _, ok := e.store.Clip(created.ID); ok {
		t.Fatal("記録も消す")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("ファイルも消す: %v", entries)
	}
}

func TestCreateClipValidation(t *testing.T) {
	e, _, _, member, _, _ := newClipEnv(t)
	now := time.Now().UnixMilli()
	for _, tc := range []struct {
		name string
		body string
	}{
		{"タイトルがない", liveClipBody("", now-60_000, now-30_000)},
		{"タイトルに改行", liveClipBody("a\nb", now-60_000, now-30_000)},
		{"タイトルが長い", liveClipBody(strings.Repeat("あ", store.MaxClipTitleLen+1), now-60_000, now-30_000)},
		{"5 秒より短い", liveClipBody("a", now-60_000, now-56_000)},
		{"60 秒より長い", liveClipBody("a", now-70_000, now-9_000)},
		{"3 時間より前", liveClipBody("a", now-4*3600_000, now-4*3600_000+30_000)},
		{"これから先", liveClipBody("a", now+60_000, now+90_000)},
		{"画質がない", fmt.Sprintf(`{"title":"a","source":"live","channelId":5,"from":%d,"to":%d}`, now-60_000, now-30_000)},
		{"元が分からない", `{"title":"a","source":"file"}`},
		{"録画のほかのファイル", `{"title":"a","source":"recorded","recordedId":3,"videoFileId":99,"start":10,"end":20}`},
	} {
		if code, body := e.do(member, "POST", "/api/kagami/clips", tc.body); code != 400 {
			t.Errorf("%s: %d %s", tc.name, code, body)
		}
	}
	if code, _ := e.do(member, "POST", "/api/kagami/clips", `{"title":"a","source":"recorded","recordedId":4,"videoFileId":30,"start":10,"end":20}`); code != 404 {
		t.Errorf("ない録画: %d", code)
	}
	if clips := e.store.Clips(); len(clips) != 0 {
		t.Fatalf("断ったら記録しない: %+v", clips)
	}
}

func TestClipFromRecordedWithComments(t *testing.T) {
	e, fake, _, member, other, dir := newClipEnv(t)
	comments := filepath.Join(filepath.Dir(dir), "comments")
	saved := savedComments{JikkyoID: "jk1", JikkyoName: "NHK", Comments: []savedComment{
		{At: 1_005_000, Text: "前"}, {At: 1_012_000, Text: "中"}, {At: 1_030_000, Text: "後"},
	}}
	if err := writeJSONFile(filepath.Join(comments, "3.json"), saved); err != nil {
		t.Fatal(err)
	}
	code, body := e.do(member, "POST", "/api/kagami/clips", `{"title":"a","source":"recorded","recordedId":3,"videoFileId":30,"start":10,"end":20,"at":1010000}`)
	if code != 202 {
		t.Fatalf("録画から作る: %d %s", code, body)
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &created)
	c := waitClip(t, e.store, created.ID)
	if c.RecordedID != 3 || c.ChannelID != 7 || c.ProgramName != "録画の番組" || c.StartAt != 1_010_000 || c.EndAt != 1_020_000 || c.Comments != 1 {
		t.Fatalf("録画のクリップ: %+v", c)
	}
	fake.mu.Lock()
	job := fake.jobs[0]
	fake.mu.Unlock()
	if job.Source != "recorded" || job.VideoFileID != 30 || !job.IsTS || job.Start != 10 || job.End != 20 {
		t.Fatalf("transcoder への依頼: %+v", job)
	}
	if code, body := e.do(other, "GET", "/api/kagami/clips/"+created.ID+"/comments", ""); code != 200 || !strings.Contains(body, `"text":"中"`) || strings.Contains(body, "前") || !strings.Contains(body, `"jikkyoName":"NHK"`) {
		t.Fatalf("クリップの時間のコメントだけ残す: %d %s", code, body)
	}
	// 放送時刻の見積もりが録画の時間から大きく外れていたら、録画の開始時刻から数える
	_, body = e.do(member, "POST", "/api/kagami/clips", `{"title":"a","source":"recorded","recordedId":3,"videoFileId":31,"start":10,"end":20,"at":1}`)
	_ = json.Unmarshal([]byte(body), &created)
	if c := waitClip(t, e.store, created.ID); c.StartAt != 1_010_000 {
		t.Fatalf("録画の開始時刻から数える: %+v", c)
	}
}

func TestClipFailure(t *testing.T) {
	e, fake, _, member, _, dir := newClipEnv(t)
	fake.fail = "選んだ範囲の途中で受信が途切れています"
	now := time.Now().UnixMilli()
	_, body := e.do(member, "POST", "/api/kagami/clips", liveClipBody("a", now-60_000, now-30_000))
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &created)
	c := waitClip(t, e.store, created.ID)
	if c.State != store.ClipFailed || c.Error != fake.fail {
		t.Fatalf("失敗を記録する: %+v", c)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("ファイルは残さない: %v", entries)
	}
	// 失敗したクリップはゴミ箱に入れられる
	if code, _ := e.do(member, "DELETE", "/api/kagami/clips/"+created.ID, ""); code != 204 {
		t.Fatalf("失敗したクリップを消す: %d", code)
	}
}

func TestFailUnfinishedClips(t *testing.T) {
	s := newTestStore(t)
	_ = s.AddClip(store.Clip{ID: "a1", State: store.ClipEncoding})
	_ = s.AddClip(store.Clip{ID: "b2", State: store.ClipReady})
	FailUnfinishedClips(Config{Logger: slog.New(slog.DiscardHandler)}, s)
	if c, _ := s.Clip("a1"); c.State != store.ClipFailed || c.Error == "" {
		t.Fatalf("作っている途中だったものは失敗にする: %+v", c)
	}
	if c, _ := s.Clip("b2"); c.State != store.ClipReady {
		t.Fatalf("できたものはそのまま: %+v", c)
	}
}

func TestPurgeExpiredClips(t *testing.T) {
	s := newTestStore(t)
	dir := t.TempDir()
	srv := &Server{cfg: Config{ClipsDir: dir, Logger: slog.New(slog.DiscardHandler)}, store: s}
	now := time.Now()
	_ = s.AddClip(store.Clip{ID: "a1", State: store.ClipReady, TrashedAt: now.Add(-trashRetention - time.Minute).UnixMilli()})
	_ = s.AddClip(store.Clip{ID: "b2", State: store.ClipReady, TrashedAt: now.UnixMilli()})
	_ = s.AddClip(store.Clip{ID: "c3", State: store.ClipReady})
	_ = os.WriteFile(srv.clipPath("a1", clipVideoExt), []byte("x"), 0o600)
	if err := srv.purgeExpiredClips(now); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Clip("a1"); ok {
		t.Fatal("期限が過ぎたものは消す")
	}
	if _, err := os.Stat(srv.clipPath("a1", clipVideoExt)); !os.IsNotExist(err) {
		t.Fatal("ファイルも消す")
	}
	for _, id := range []string{"b2", "c3"} {
		if _, ok := s.Clip(id); !ok {
			t.Fatalf("%s は残す", id)
		}
	}
}
