package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

type env struct {
	t          *testing.T
	srv        *httptest.Server
	store      *store.Store
	epgPaths   []string
	viewerSeen string
	memberID   string
	// チューナーが受信しているチャンネル（GET /api/play/tuners の channels）
	tunerChannels string
	// 最後の GET /api/play/tuners のクエリ（string）
	tunerQuery atomic.Value
	lastBody   string
	// server が出したログ
	logs lockedBuffer
}

// lockedBuffer はハンドラーの goroutine とテストから同時に触れるログの書き先
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, nil)
}

// newEnvWith は設定を変えた newEnv
func newEnvWith(t *testing.T, configure func(*Config)) *env {
	t.Helper()
	e := &env{t: t, tunerChannels: `[5]`}
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.epgPaths = append(e.epgPaths, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/reserves":
			w.WriteHeader(201)
			io.WriteString(w, `{"reserveId":42}`)
		case r.URL.Path == "/api/recording":
			io.WriteString(w, `{"records":[{"name":"ニュース","channelId":7,"endAt":1}],"total":1}`)
		case r.URL.Path == "/api/recorded/3":
			io.WriteString(w, `{"id":3,"name":"ドラマ","videoFiles":[{"id":30,"type":"ts"},{"id":31,"type":"encoded"}]}`)
		case r.URL.Path == "/api/recorded/404":
			http.NotFound(w, r)
		default:
			io.WriteString(w, `[]`)
		}
	}))
	transcoder := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			io.WriteString(w, `{"status":"ok"}`)
			return
		}
		if r.URL.Path == "/api/play/tuners" {
			e.tunerQuery.Store(r.URL.RawQuery)
			io.WriteString(w, `{"total":1,"free":0,"channels":`+e.tunerChannels+`}`)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/api/play/sessions" {
			io.WriteString(w, `[{"viewer":"`+e.memberID+`","source":{"kind":"live","channelId":5}},{"viewer":"z","status":"error","source":{"kind":"live","channelId":5}},{"viewer":"x","source":{"kind":"recorded","videoFileId":1}},{"viewer":"y","source":{"kind":"live","channelId":9,"ambient":true}}]`)
			return
		}
		e.viewerSeen = r.Header.Get(viewerHeader)
		b, _ := io.ReadAll(r.Body)
		e.lastBody = string(b)
		w.WriteHeader(201)
		io.WriteString(w, `{}`)
	}))
	t.Cleanup(epg.Close)
	t.Cleanup(transcoder.Close)

	s := newTestStore(t)
	e.store = s
	epgURL, _ := url.Parse(epg.URL)
	trURL, _ := url.Parse(transcoder.URL)
	cfg := Config{EPGStationURL: epgURL, TranscoderURL: trURL, AvatarDir: filepath.Join(t.TempDir(), "avatars"), Logger: slog.New(slog.NewTextHandler(&e.logs, nil))}
	if configure != nil {
		configure(&cfg)
	}
	e.srv = serveTest(t, cfg, s)
	t.Cleanup(e.srv.Close)
	return e
}

// newTestStore はテストごとの一時ディレクトリに store を作る
// serveTest は New のテスト用のサーバー。応答を返したあとの処理が、作業用のディレクトリを消すより先に終わるのを待つ
func serveTest(t *testing.T, cfg Config, s *store.Store) *httptest.Server {
	t.Helper()
	h, srv := newHandler(cfg, s)
	ts := httptest.NewServer(h)
	t.Cleanup(srv.background.Wait)
	t.Cleanup(srv.tvs.stopTimers)
	t.Cleanup(ts.Close)
	return ts
}

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kagami.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *env) client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func (e *env) do(c *http.Client, method, path, body string) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	res, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func (e *env) login(name, password string) *http.Client {
	c := e.client()
	if code, body := e.do(c, "POST", "/api/auth/login", `{"name":"`+name+`","password":"`+password+`"}`); code != 200 {
		e.t.Fatalf("ログイン: %d %s", code, body)
	}
	return c
}

func TestSetupThenRoles(t *testing.T) {
	e := newEnv(t)
	anon := e.client()

	if code, body := e.do(anon, "GET", "/api/auth/status", ""); code != 200 || !strings.Contains(body, `"setupRequired":true`) {
		t.Fatalf("最初は初期設定が必要: %d %s", code, body)
	}
	if code, _ := e.do(anon, "GET", "/api/epg/channels", ""); code != 401 {
		t.Fatalf("ログインしていなければ 401: %d", code)
	}

	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	if code, _ := e.do(anon, "POST", "/api/auth/setup", `{"name":"evil","password":"password1"}`); code != 409 {
		t.Fatalf("初期設定は一度だけ: %d", code)
	}
	if code, _ := e.do(admin, "POST", "/api/users", `{"name":"家族","password":"password1"}`); code != 201 {
		t.Fatalf("管理者はユーザーを作れる: %d", code)
	}

	member := e.login("家族", "password1")
	// 上から順に送る（管理者が予約を消すのは、一般ユーザーが断られたあと）
	access := []struct {
		name   string
		client *http.Client
		method string
		path   string
		body   string
		want   int
	}{
		{"一般ユーザーはユーザーを作れない", member, "POST", "/api/users", `{"name":"x","password":"password1"}`, 403},
		{"番組表は見られる", member, "GET", "/api/epg/schedules", "", 200},
		{"一般ユーザーは予約を消せない", member, "DELETE", "/api/epg/reserves/1", "", 403},
		{"一般ユーザーはルールを見られない", member, "GET", "/api/epg/rules", "", 403},
		{"一般ユーザーはアンテナの受信状況を測れない", member, "GET", "/api/play/antenna/1", "", 403},
		{"管理者はアンテナの受信状況を測れる（transcoder に届く）", admin, "GET", "/api/play/antenna/1", "", 201},
		{"管理者は予約を消せる", admin, "DELETE", "/api/epg/reserves/1", "", 200},
		{"許可リストにない API は管理者でも 404", admin, "DELETE", "/api/epg/streams", "", 404},
		{"パスを崩しても通さない", admin, "GET", "/api/epg/../epg/streams", "", 404},
	}
	for _, a := range access {
		if code, _ := e.do(a.client, a.method, a.path, a.body); code != a.want {
			t.Fatalf("%s: %s %s が %d（期待は %d）", a.name, a.method, a.path, code, a.want)
		}
	}
	for _, p := range e.epgPaths {
		if strings.Contains(p, "streams") {
			t.Errorf("EPGStation に届いてはいけない: %s", p)
		}
	}
}

func TestReserveOwnerAndViewer(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`)
	e.do(admin, "POST", "/api/users", `{"name":"家族","password":"password1"}`)
	member := e.login("家族", "password1")
	for _, u := range e.store.Users() {
		if u.Name == "家族" {
			e.memberID = u.ID
		}
	}

	if code, body := e.do(member, "POST", "/api/epg/reserves", `{"programId":1}`); code != 201 || body != `{"reserveId":42}` {
		t.Fatalf("予約の応答はそのまま返す: %d %s", code, body)
	}
	_, body := e.do(admin, "GET", "/api/kagami/owners", "")
	var owners store.Owners
	_ = json.Unmarshal([]byte(body), &owners)
	if owners.Reserves["42"] != e.memberID {
		t.Fatalf("予約した人を記録する: %s", body)
	}

	// 視聴者の名前はヘッダーを偽っても上書きする
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/play/sessions", strings.NewReader(`{}`))
	req.Header.Set(viewerHeader, "someone-else")
	res, err := member.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if e.viewerSeen != e.memberID {
		t.Fatalf("transcoder には本人の ID を渡す: %q", e.viewerSeen)
	}
	if code, _ := e.do(member, "GET", "/api/play/sessions", ""); code != 404 {
		t.Fatalf("セッションの一覧は外に出さない: %d", code)
	}

	code, body := e.do(member, "GET", "/api/kagami/tuner", "")
	if code != 200 || !strings.Contains(body, `"viewers":[{"userId":"`+e.memberID+`","channelId":5}]`) || !strings.Contains(body, `"recordings":[{"name":"ニュース","channelId":7,"endAt":1}]`) {
		t.Fatalf("ライブの視聴者と録画中の番組: %d %s", code, body)
	}

	// 開いていても、そのチャンネルをチューナーが受信していなければ視聴中にしない
	e.tunerChannels = `[]`
	if _, body := e.do(member, "GET", "/api/kagami/tuner", ""); !strings.Contains(body, `"viewers":[]`) {
		t.Fatalf("チューナーが動いていなければ視聴者は出さない: %s", body)
	}

	// チューナーの状態を読めなければ視聴者は出さず、Config の Logger に理由を残す
	e.tunerChannels = `x`
	if _, body := e.do(member, "GET", "/api/kagami/tuner", ""); !strings.Contains(body, `"viewers":[]`) {
		t.Fatalf("チューナーの状態が分からなければ視聴者は出さない: %s", body)
	}
	if !strings.Contains(e.logs.String(), "チューナーの状態を取得できません") {
		t.Fatalf("Config の Logger に出す: %s", e.logs.String())
	}
}

func TestCrossOriginWrite(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	e.do(c, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`)
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/epg/reserves", strings.NewReader(`{}`))
	req.Header.Set("Origin", "http://evil.example")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("別のサイトからの書き込みは断る: %d", res.StatusCode)
	}
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestProfileAndAvatar(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`)
	e.do(admin, "POST", "/api/users", `{"name":"家族","password":"password1"}`)
	member := e.login("家族", "password1")

	if code, body := e.do(member, "PUT", "/api/auth/profile", `{"displayName":"おかあさん"}`); code != 200 || !strings.Contains(body, `"displayName":"おかあさん"`) {
		t.Fatalf("表示名を変える: %d %s", code, body)
	}

	put := func(body []byte) (int, string) {
		req, _ := http.NewRequest("PUT", e.srv.URL+"/api/auth/avatar", bytes.NewReader(body))
		res, err := member.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, _ := put([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)); code != 400 {
		t.Fatalf("SVG は受け付けない: %d", code)
	}
	if code, _ := put(pngBytes(t, 2000, 10)); code != 400 {
		t.Fatalf("大きすぎる画像は断る: %d", code)
	}
	code, body := put(pngBytes(t, 256, 256))
	if code != 200 || strings.Contains(body, `"avatarVersion":0`) {
		t.Fatalf("PNG は保存する: %d %s", code, body)
	}

	// ほかのユーザーからも表示名とアイコンが見える（ログイン名は見せない）
	code, body = e.do(admin, "GET", "/api/kagami/people", "")
	if code != 200 || !strings.Contains(body, `"displayName":"おかあさん"`) || strings.Contains(body, "家族") {
		t.Fatalf("people: %d %s", code, body)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/kagami/avatars/"+userID(t, e, "家族"), nil)
	res, err := admin.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("アイコンを返す: %d %v", res.StatusCode, res.Header)
	}

	if code, body := e.do(member, "DELETE", "/api/auth/avatar", ""); code != 200 || !strings.Contains(body, `"avatarVersion":0`) {
		t.Fatalf("アイコンを消す: %d %s", code, body)
	}
	if code, _ := e.do(admin, "GET", "/api/kagami/avatars/"+userID(t, e, "家族"), ""); code != 404 {
		t.Fatalf("消したアイコンは 404: %d", code)
	}
}

func TestDeleteUserRemovesAvatar(t *testing.T) {
	var dir string
	e := newEnvWith(t, func(cfg *Config) { dir = cfg.AvatarDir })
	admin := e.client()
	e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`)
	e.do(admin, "POST", "/api/users", `{"name":"家族","password":"password1"}`)
	id := userID(t, e, "家族")
	path := filepath.Join(dir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, body := e.do(admin, "DELETE", "/api/users/"+id, ""); code != 204 {
		t.Fatalf("ユーザーを消す: %d %s", code, body)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("消したユーザーのアイコンは残さない: %v", err)
	}
}

func userID(t *testing.T, e *env, name string) string {
	t.Helper()
	for _, u := range e.store.Users() {
		if u.Name == name {
			return u.ID
		}
	}
	t.Fatalf("%s がいない", name)
	return ""
}

func TestHomeChannel(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`)
	e.memberID = userID(t, e, "pithos")

	// 視聴中のチャンネルが最優先（流しておく再生は数えない）
	code, body := e.do(admin, "GET", "/api/kagami/home", "")
	if code != 200 || body != "{\"channelId\":5,\"reason\":\"viewing\"}\n" {
		t.Fatalf("視聴中のチャンネル: %d %s", code, body)
	}
	_, body = e.do(admin, "GET", "/api/kagami/tuner", "")
	if strings.Contains(body, `"channelId":9`) {
		t.Fatalf("流しておく再生は視聴者に出さない: %s", body)
	}

	// 視聴を始めたチャンネルを覚える（流しておく再生は覚えない）
	e.do(admin, "POST", "/api/play/sessions", `{"source":{"kind":"live","channelId":11},"quality":"720p"}`)
	e.do(admin, "POST", "/api/play/sessions", `{"source":{"kind":"live","channelId":12,"ambient":true},"quality":"720p"}`)
	if got := e.store.LastLiveChannel(); got != 11 {
		t.Fatalf("最後に見たチャンネル: %d", got)
	}
	if e.lastBody == "" || !strings.Contains(e.lastBody, `"channelId":12`) {
		t.Fatalf("本文はそのまま transcoder に渡す: %q", e.lastBody)
	}
}

func TestHealthz(t *testing.T) {
	e := newEnv(t)
	// ログインしなくても見られる（Docker のヘルスチェックから呼ぶ）
	if code, body := e.do(e.client(), "GET", "/healthz", ""); code != 200 || !strings.Contains(body, `"epgstation":"ok"`) || !strings.Contains(body, `"transcoder":"ok"`) {
		t.Fatalf("healthz: %d %s", code, body)
	}
}
