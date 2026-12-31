package server

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// tvEnv は管理者・一般ユーザー・登録済みの TV（Cookie だけを持つクライアント）
type tvEnv struct {
	*env
	admin, member, tv *http.Client
	adminID           string
	tvID              string
}

func newTVEnv(t *testing.T) *tvEnv {
	t.Helper()
	return newTVEnvWith(t, nil)
}

func newTVEnvWith(t *testing.T, configure func(*Config)) *tvEnv {
	t.Helper()
	e := newEnvWith(t, configure)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	if code, body := e.do(admin, "POST", "/api/users", `{"name":"家族","password":"password1"}`); code != 201 {
		t.Fatalf("ユーザーの作成: %d %s", code, body)
	}
	member := e.login("家族", "password1")
	te := &tvEnv{env: e, admin: admin, member: member, tv: e.client()}
	for _, u := range e.store.Users() {
		if u.Name == "pithos" {
			te.adminID = u.ID
		}
	}

	// TV がコードを出し、管理者がそのコードで登録する
	code, body := e.do(te.tv, "POST", "/api/tv/pairing", "")
	if code != 201 {
		t.Fatalf("コードの発行: %d %s", code, body)
	}
	var pairing struct{ ID, Code string }
	_ = json.Unmarshal([]byte(body), &pairing)
	if code, body := e.do(te.tv, "GET", "/api/tv/pairing/"+pairing.ID, ""); code != 200 || !strings.Contains(body, "pending") {
		t.Fatalf("登録前は pending: %d %s", code, body)
	}
	if code, _ := e.do(member, "POST", "/api/kagami/tvs", `{"code":"`+pairing.Code+`","name":"リビング"}`); code != 403 {
		t.Fatalf("一般ユーザーは TV を登録できない: %d", code)
	}
	if code, _ := e.do(admin, "POST", "/api/kagami/tvs", `{"code":"000000x","name":"リビング"}`); code != 404 {
		t.Fatalf("違うコードは 404: %d", code)
	}
	if code, body := e.do(admin, "POST", "/api/kagami/tvs", `{"code":"`+pairing.Code+`","name":"リビング"}`); code != 201 {
		t.Fatalf("管理者は TV を登録できる: %d %s", code, body)
	}
	if code, body := e.do(te.tv, "GET", "/api/tv/pairing/"+pairing.ID, ""); code != 200 || !strings.Contains(body, "approved") {
		t.Fatalf("登録したら approved: %d %s", code, body)
	}
	if code, _ := e.do(te.tv, "GET", "/api/tv/pairing/"+pairing.ID, ""); code != 404 {
		t.Fatalf("トークンは一度だけ渡す: %d", code)
	}
	code, body = e.do(te.tv, "GET", "/api/tv/self", "")
	if code != 200 {
		t.Fatalf("登録した TV は自分の状態を読める: %d %s", code, body)
	}
	var self tvView
	_ = json.Unmarshal([]byte(body), &self)
	te.tvID = self.ID
	if self.Name != "リビング" || self.Power || !self.Settings.Captions || self.Settings.Volume != 50 {
		t.Fatalf("登録したばかりの TV: %+v", self)
	}
	return te
}

// connect は TV の SSE につなぎ、つながったと数えられるまで待つ。返した関数かテストの終わりで切る
func (e *tvEnv) connect() func() {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	e.t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/api/tv/events", nil)
	res, err := e.tv.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { res.Body.Close() })
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		e.t.Fatalf("TV の SSE: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "data: ") {
		e.t.Fatalf("最初に状態を送る: %q %v", line, err)
	}
	if v := e.view(); !v.Connected {
		e.t.Fatalf("つないだら connected: %+v", v)
	}
	return func() {
		cancel()
		res.Body.Close()
	}
}

// waitView は TV の状態が ok を満たすまで待つ
func (e *tvEnv) waitView(what string, ok func(tvView) bool) tvView {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		v := e.view()
		if ok(v) {
			return v
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("%s: %+v", what, v)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (e *tvEnv) view() tvView {
	e.t.Helper()
	code, body := e.do(e.member, "GET", "/api/kagami/tvs", "")
	if code != 200 {
		e.t.Fatalf("TV の一覧: %d %s", code, body)
	}
	var views []tvView
	_ = json.Unmarshal([]byte(body), &views)
	if len(views) != 1 {
		e.t.Fatalf("TV は 1 台: %s", body)
	}
	return views[0]
}

func (e *tvEnv) control(c *http.Client, body string) (int, string) {
	return e.do(c, "POST", "/api/kagami/tvs/"+e.tvID+"/control", body)
}

func TestTVControl(t *testing.T) {
	e := newTVEnv(t)
	if v := e.view(); v.Settings.Comments || !v.Settings.Captions || v.Settings.Volume != 50 {
		t.Fatalf("登録したときは、字幕だけを出し、実況コメントは流さない: %+v", v.Settings)
	}
	if code, _ := e.control(e.member, `{"power":true,"channelId":5}`); code != 409 {
		t.Fatalf("TV がつながっていなければ操作できない: %d", code)
	}
	e.connect()

	if code, _ := e.control(e.member, `{"channelId":5}`); code != 409 {
		t.Fatalf("オフのときはチャンネルを変えられない: %d", code)
	}
	if code, _ := e.control(e.member, `{"volume":101}`); code != 400 {
		t.Fatalf("音量は 100 まで: %d", code)
	}
	// 断った要求では、一緒に送った音量なども変えない
	if code, _ := e.control(e.member, `{"channelId":5,"volume":10,"muted":true}`); code != 409 {
		t.Fatalf("オフのときはチャンネルを変えられない: %d", code)
	}
	if v := e.view(); v.Settings.Volume != 50 || v.Settings.Muted {
		t.Fatalf("断ったら音量も変えない: %+v", v.Settings)
	}
	if code, body := e.control(e.member, `{"power":true,"channelId":5,"volume":30,"comments":false}`); code != 200 {
		t.Fatalf("つける: %d %s", code, body)
	}
	v := e.view()
	if !v.Power || v.ChannelID != 5 || v.Operator == nil || v.Operator.DisplayName != "家族" ||
		v.Settings.Volume != 30 || v.Settings.Comments || !v.Settings.Captions {
		t.Fatalf("つけた人が視聴者になる: %+v", v)
	}
	// 音量だけ変えても、視聴者は変わらない
	if code, _ := e.control(e.admin, `{"muted":true}`); code != 200 {
		t.Fatalf("消音: %d", code)
	}
	if v := e.view(); v.Operator.DisplayName != "家族" || !v.Settings.Muted {
		t.Fatalf("音の操作では視聴者は変わらない: %+v", v)
	}
	// チャンネルを変えた人が視聴者になる
	if code, _ := e.control(e.admin, `{"channelId":9}`); code != 200 {
		t.Fatalf("チャンネルを変える: %d", code)
	}
	if v := e.view(); v.ChannelID != 9 || v.Operator.DisplayName != "pithos" {
		t.Fatalf("チャンネルを変えた人が視聴者になる: %+v", v)
	}
	if code, _ := e.control(e.member, `{"power":false}`); code != 200 {
		t.Fatalf("消す: %d", code)
	}
	if v := e.view(); v.Power || v.ChannelID != 0 || v.Operator != nil {
		t.Fatalf("消したらチャンネルと視聴者も消える: %+v", v)
	}
	// チャンネルを指定せずにつけると、トップページと同じチャンネル（だれかが見ているチャンネル）にする
	if code, _ := e.control(e.member, `{"power":true}`); code != 200 {
		t.Fatalf("チャンネルを指定せずにつける: %d", code)
	}
	if v := e.view(); v.ChannelID != 5 {
		t.Fatalf("トップページと同じチャンネル: %+v", v)
	}
}

// TV のトークンで使えるのは視聴に要る API だけで、権限は一般ユーザーに落とす
func TestTVAccess(t *testing.T) {
	e := newTVEnv(t)
	e.connect()
	if code, _ := e.do(e.tv, "POST", "/api/play/sessions", `{"source":{"kind":"live","channelId":5}}`); code != 401 {
		t.Fatalf("オフの TV は再生できない: %d", code)
	}
	// 管理者がつけても、TV からは管理者の権限を使えない
	if code, _ := e.control(e.admin, `{"power":true,"channelId":5}`); code != 200 {
		t.Fatalf("つける: %d", code)
	}
	access := []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/epg/channels", "", 200},
		{"GET", "/api/epg/schedules/broadcasting", "", 200},
		{"POST", "/api/play/sessions", `{"source":{"kind":"live","channelId":5}}`, 201},
		{"POST", "/api/play/sessions/abc/heartbeat", "", 201},
		{"POST", "/api/epg/reserves", `{}`, 401},
		{"GET", "/api/epg/rules", "", 401},
		{"GET", "/api/epg/recorded", "", 401},
		{"GET", "/api/play/antenna/1", "", 401},
		{"GET", "/api/play/tuners", "", 401},
		{"GET", "/api/users", "", 401},
		{"GET", "/api/kagami/tvs", "", 401},
		{"POST", "/api/kagami/tvs/" + e.tvID + "/control", `{"power":false}`, 401},
		{"PUT", "/api/kagami/experimental", `{"enabled":true}`, 401},
		{"GET", "/api/kagami/history", "", 401},
		{"GET", "/api/auth/status", "", 200},
		// 再生位置に server の時計の時刻を付けるため、時計は読める
		{"GET", "/api/kagami/clock", "", 200},
	}
	for _, a := range access {
		code, body := e.do(e.tv, a.method, a.path, a.body)
		if code != a.want {
			t.Fatalf("TV から %s %s が %d（期待は %d）: %s", a.method, a.path, code, a.want, body)
		}
		if a.path == "/api/auth/status" && strings.Contains(body, `"user"`) {
			t.Fatalf("TV はログインしていることにならない: %s", body)
		}
	}
	// CM の区間は、流しているチャンネルのものだけ読める
	if code, _ := e.do(e.tv, "GET", "/api/kagami/live/9/cm", ""); code != 401 {
		t.Fatalf("流していないチャンネルの CM の区間は読めない: %d", code)
	}
	if code, body := e.do(e.tv, "GET", "/api/kagami/live/5/cm", ""); code == 401 {
		t.Fatalf("流しているチャンネルの CM の区間は読める: %d %s", code, body)
	}
	if code, _ := e.do(e.tv, "GET", "/api/kagami/recorded/1/cm", ""); code != 401 {
		t.Fatalf("流していない録画の CM は読めない: %d", code)
	}
	// 再生はつけた人として数える
	if code, _ := e.do(e.tv, "POST", "/api/play/sessions", `{"source":{"kind":"live","channelId":5}}`); code != 201 || e.viewerSeen != e.adminID {
		t.Fatalf("再生はつけた人として数える: %d %q", code, e.viewerSeen)
	}
	if code, _ := e.do(e.tv, "GET", "/api/tv/self", ""); code != 200 {
		t.Fatalf("自分の状態は読める: %d", code)
	}
	// 消したあとも、再生を止めること（セッションの終了）だけはできる
	if code, _ := e.control(e.member, `{"power":false}`); code != 200 {
		t.Fatalf("消す: %d", code)
	}
	if code, _ := e.do(e.tv, "DELETE", "/api/play/sessions/abc", ""); code != 201 {
		t.Fatalf("消したあとのセッションの終了は transcoder に届く: %d", code)
	}
	for _, p := range []string{"/api/play/sessions/abc/heartbeat", "/api/play/sessions/abc/hls/index.m3u8"} {
		if code, _ := e.do(e.tv, "GET", p, ""); code != 401 {
			t.Fatalf("消したあとの %s は通さない: %d", p, code)
		}
	}
	if code, _ := e.do(e.client(), "DELETE", "/api/play/sessions/abc", ""); code != 401 {
		t.Fatalf("登録していない端末はセッションを止められない: %d", code)
	}
	// 登録を消したら、TV は何もできなくなる
	if code, _ := e.do(e.admin, "DELETE", "/api/kagami/tvs/"+e.tvID, ""); code != 204 {
		t.Fatalf("登録を消す: %d", code)
	}
	for _, p := range []string{"/api/tv/self", "/api/epg/channels"} {
		if code, _ := e.do(e.tv, "GET", p, ""); code != 401 {
			t.Fatalf("消した TV から %s: %d", p, code)
		}
	}
}

// チューナーに空きがなくて止まったら、録画中のチャンネル（テストでは 7）へ移す
func TestTVFallbackToRecording(t *testing.T) {
	e := newTVEnv(t)
	// チャンネル 5 を受信しているあいだは、一時的な失敗として移らない
	e.tunerChannels = `[5]`
	e.connect()
	if code, _ := e.control(e.member, `{"power":true,"channelId":5}`); code != 200 {
		t.Fatalf("つける: %d", code)
	}
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"error","error":"x","channelId":5}`); code != 204 {
		t.Fatalf("報告: %d", code)
	}
	time.Sleep(200 * time.Millisecond)
	if v := e.view(); v.ChannelID != 5 {
		t.Fatalf("受信しているチャンネルからは移らない: %+v", v)
	}
	e.tunerChannels = `[7]`
	if code, _ := e.control(e.member, `{"power":true,"channelId":5}`); code != 200 {
		t.Fatalf("つける: %d", code)
	}
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"bad","channelId":5}`); code != 400 {
		t.Fatalf("知らない状態は断る: %d", code)
	}
	// 視聴用ページは開き直すたびに starting を報告する
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"starting","channelId":5}`); code != 204 {
		t.Fatalf("報告: %d", code)
	}
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"error","error":"受信が止まりました","channelId":5}`); code != 204 {
		t.Fatalf("報告: %d", code)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		v := e.view()
		if v.ChannelID == 7 {
			if v.Notice == "" || v.Operator == nil || v.Operator.DisplayName != "家族" {
				t.Fatalf("移したことを知らせ、視聴者はそのまま: %+v", v)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("録画中のチャンネルへ移らない: %+v", v)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// 空きは、見られなかったチャンネルを受信できるチューナーで数えてもらう
	if q, _ := e.tunerQuery.Load().(string); q != "channelId=5" {
		t.Fatalf("チューナーの問い合わせ: %q", q)
	}
	// 操作したら知らせは消える
	if code, _ := e.control(e.member, `{"channelId":5}`); code != 200 {
		t.Fatalf("チャンネルを変える: %d", code)
	}
	if v := e.view(); v.Notice != "" {
		t.Fatalf("操作したら知らせは消える: %+v", v)
	}
}

func TestFallbackChannel(t *testing.T) {
	recs := []recordingItem{{ChannelID: 7}, {ChannelID: 8}}
	if got := fallbackChannel(recs, 5); got != 7 {
		t.Fatalf("録画中のチャンネルへ移る: %d", got)
	}
	if got := fallbackChannel(recs, 8); got != 0 {
		t.Fatalf("見ていたチャンネルを録画しているなら移らない: %d", got)
	}
	if got := fallbackChannel(nil, 5); got != 0 {
		t.Fatalf("録画がなければ移らない: %d", got)
	}
}

// 接続が切れたまま猶予を過ぎたら、TV をオフにする（次に起動したときに勝手に再生しない）。猶予のうちにつなぎ直せば続ける
func TestTVOffline(t *testing.T) {
	e := newTVEnvWith(t, func(c *Config) { c.TVOfflineGrace = 300 * time.Millisecond })
	disconnect := e.connect()
	if code, _ := e.control(e.member, `{"power":true,"channelId":5}`); code != 200 {
		t.Fatalf("つける: %d", code)
	}
	disconnect()
	e.waitView("切れたら connected が false", func(v tvView) bool { return !v.Connected })
	if code, _ := e.control(e.member, `{"channelId":9}`); code != 409 {
		t.Fatalf("つながっていない TV のチャンネルは変えられない: %d", code)
	}
	// 猶予のうちにつなぎ直したら、オンのまま
	disconnect = e.connect()
	time.Sleep(500 * time.Millisecond)
	if v := e.view(); !v.Power || v.ChannelID != 5 {
		t.Fatalf("猶予のうちにつなぎ直したらオンのまま: %+v", v)
	}
	disconnect()
	e.waitView("猶予を過ぎたらオフ", func(v tvView) bool { return !v.Power && !v.Connected })
	// つながっていなくても消すことはできる
	if code, _ := e.control(e.member, `{"power":false}`); code != 200 {
		t.Fatalf("つながっていない TV も消せる: %d", code)
	}
}

// kagami-tv の配布と、TV のトークン（Bearer）での接続
func TestTVAgent(t *testing.T) {
	agentDir := t.TempDir()
	bin := []byte("kagami-tv arm64")
	if err := os.WriteFile(filepath.Join(agentDir, "kagami-tv-linux-arm64"), bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "secret.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := newTVEnvWith(t, func(c *Config) { c.TVAgentDir = agentDir })
	anon := e.client()

	code, body := e.do(anon, "GET", "/api/tv/agent/manifest", "")
	sum := sha256.Sum256(bin)
	sha := hex.EncodeToString(sum[:])
	if code != 200 || !strings.Contains(body, `"linux-arm64":{"sha256":"`+sha+`","path":"/api/tv/agent/kagami-tv-linux-arm64"}`) {
		t.Fatalf("manifest: %d %s", code, body)
	}
	if code, body := e.do(anon, "GET", "/api/tv/agent/kagami-tv-linux-arm64", ""); code != 200 || body != string(bin) {
		t.Fatalf("バイナリ: %d %q", code, body)
	}
	for _, p := range []string{"/api/tv/agent/secret.txt", "/api/tv/agent/..%2fkagami.json"} {
		if code, _ := e.do(anon, "GET", p, ""); code != 404 {
			t.Fatalf("配るもの以外は読めない %s: %d", p, code)
		}
	}
	code, body = e.do(anon, "GET", "/api/tv/agent/install.sh", "")
	if code != 200 || !strings.Contains(body, "KAGAMI_URL='"+e.srv.URL+"'") || strings.Contains(body, "@KAGAMI_URL@") {
		t.Fatalf("install.sh に server の URL を埋め込む: %d", code)
	}

	// TV のトークンを Bearer で送る（エージェント）
	token := e.tvToken()
	bearer := func(method, path string) (int, string) {
		req, _ := http.NewRequest(method, e.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, _ := bearer("GET", "/api/tv/self"); code != 200 {
		t.Fatalf("Bearer で自分の状態を読める: %d", code)
	}

	// TV がリモコンで消されたら、エージェントが知らせてオフにする
	disconnect := e.connect()
	if code, _ := e.control(e.member, `{"power":true,"channelId":5}`); code != 200 {
		t.Fatalf("つける: %d", code)
	}
	if code, _ := e.do(anon, "POST", "/api/tv/agent/off", ""); code != 401 {
		t.Fatalf("トークンがなければ断る: %d", code)
	}
	if v := e.view(); !v.Power {
		t.Fatalf("断ったらオンのまま: %+v", v)
	}
	for range 2 { // オフのときに呼んでも何もしない
		if code, body := bearer("POST", "/api/tv/agent/off"); code != 204 {
			t.Fatalf("消えたことを知らせる: %d %s", code, body)
		}
		if v := e.view(); v.Power || v.ChannelID != 0 || v.Operator != nil {
			t.Fatalf("オフになる: %+v", v)
		}
	}
	disconnect()
	e.waitView("ページが切れる", func(v tvView) bool { return !v.Connected })

	// エージェントがつないでも、視聴用ページがつながっていることにはならない
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/api/tv/agent/events?sha=old", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if line, _ := bufio.NewReader(res.Body).ReadString('\n'); !strings.HasPrefix(line, "data: ") {
		t.Fatalf("エージェントにも状態を送る: %q", line)
	}
	v := e.waitView("エージェントがつながる", func(v tvView) bool { return v.Agent != nil })
	if v.Connected || !v.Agent.Outdated {
		t.Fatalf("ページはつながっておらず、エージェントは古い: %+v %+v", v, v.Agent)
	}
	cancel()
	e.waitView("エージェントが切れる", func(v tvView) bool { return v.Agent == nil })

	req, _ = http.NewRequest("GET", e.srv.URL+"/api/tv/agent/events?sha="+sha, nil)
	req.Header.Set("Authorization", "Bearer wrong")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 401 {
		t.Fatalf("違うトークンは断る: %v %v", res.StatusCode, err)
	}
}

// tvToken は TV のクライアントが持つ Cookie（トークン）
func (e *tvEnv) tvToken() string {
	u, _ := url.Parse(e.srv.URL)
	for _, c := range e.tv.Jar.Cookies(u) {
		if c.Name == tvCookieName {
			return c.Value
		}
	}
	e.t.Fatal("TV の Cookie がない")
	return ""
}

// 受信状況とデータ放送の状態は視聴用ページが報告し、データ放送の操作はスマホから視聴用ページへ渡す
func TestTVDatacast(t *testing.T) {
	e := newTVEnv(t)
	e.connect()
	if code, _ := e.control(e.member, `{"datacast":true}`); code != 409 {
		t.Fatalf("オフのときはデータ放送を出せない: %d", code)
	}
	if code, _ := e.control(e.member, `{"power":true,"channelId":5}`); code != 200 {
		t.Fatalf("つける: %d", code)
	}
	report := `{"status":"playing","channelId":5,"signal":{"packets":1000,"errors":2,"idleSeconds":0},` +
		`"datacast":{"open":true,"loaded":true,"visible":true,"usedKeys":["basic","data-button"]}}`
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", report); code != 204 {
		t.Fatalf("報告: %d", code)
	}
	v := e.view()
	if p := v.Playback; p == nil || p.Signal == nil || p.Signal.Errors != 2 || p.Datacast == nil ||
		!p.Datacast.Visible || len(p.Datacast.UsedKeys) != 2 {
		t.Fatalf("報告した受信状況とデータ放送の状態をスマホに出す: %+v", v.Playback)
	}
	// 再生を始めたあとで映像が止まったら、リモコンに出す
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"stalled","channelId":5}`); code != 204 {
		t.Fatalf("止まったことの報告: %d", code)
	}
	if p := e.view().Playback; p == nil || p.Status != tvStalled {
		t.Fatalf("止まっていることをスマホに出す: %+v", p)
	}
	for _, bad := range []string{
		`{"status":"frozen","channelId":5}`,
		`{"status":"playing","channelId":5,"signal":{"packets":-1,"errors":0,"idleSeconds":0}}`,
		`{"status":"playing","channelId":5,"datacast":{"usedKeys":["1","2","3","4","5","6","7","8","9"]}}`,
	} {
		if code, _ := e.do(e.tv, "POST", "/api/tv/report", bad); code != 400 {
			t.Fatalf("正しくない報告は断る: %d %s", code, bad)
		}
	}

	for _, bad := range []string{`{"datacastKey":0}`, `{"datacastKey":25}`} {
		if code, _ := e.control(e.member, bad); code != 400 {
			t.Fatalf("知らないキーは断る: %d %s", code, bad)
		}
	}
	if code, _ := e.control(e.member, `{"datacast":true}`); code != 200 {
		t.Fatalf("データ放送を出す: %d", code)
	}
	if code, _ := e.control(e.member, `{"datacastKey":21}`); code != 200 {
		t.Fatalf("青を押す: %d", code)
	}
	v = e.view()
	first := v.DatacastKey
	if !v.DatacastOpen || first == nil || first.Key != 21 {
		t.Fatalf("押したキーを視聴用ページに渡す: %+v", v)
	}
	if code, _ := e.control(e.member, `{"datacastKey":21}`); code != 200 {
		t.Fatalf("もう一度押す: %d", code)
	}
	if v := e.view(); v.DatacastKey == nil || v.DatacastKey.Seq <= first.Seq {
		t.Fatalf("同じキーでも押すたびに番号を増やす: %+v", v.DatacastKey)
	}
	// オフにしたら閉じる
	if code, _ := e.control(e.member, `{"power":false}`); code != 200 {
		t.Fatalf("消す: %d", code)
	}
	if code, _ := e.control(e.member, `{"power":true,"channelId":5}`); code != 200 {
		t.Fatalf("つける: %d", code)
	}
	if v := e.view(); v.DatacastOpen {
		t.Fatalf("オフにしたらデータ放送を閉じる: %+v", v)
	}
}

// スマホの録画のページから TV で録画を流し、チャンネルを選ぶとライブに戻る
func TestTVRecorded(t *testing.T) {
	e := newTVEnv(t)
	e.connect()
	play := `{"recorded":{"id":3,"videoFileId":31,"position":120}}`
	if code, _ := e.control(e.member, play); code != 409 {
		t.Fatalf("オフのときは電源も入れないと流せない: %d", code)
	}
	for _, bad := range []string{
		`{"power":true,"recorded":{"id":3,"videoFileId":31,"position":-1}}`,
		`{"power":true,"recorded":{"id":0,"videoFileId":31,"position":0}}`,
		`{"power":true,"channelId":5,"recorded":{"id":3,"videoFileId":31,"position":0}}`,
	} {
		if code, _ := e.control(e.member, bad); code != 400 {
			t.Fatalf("正しくない録画は断る %s: %d", bad, code)
		}
	}
	if code, _ := e.control(e.member, `{"power":true,"volume":10,"recorded":{"id":404,"videoFileId":1,"position":0}}`); code != 404 {
		t.Fatalf("ない録画は 404: %d", code)
	}
	if code, _ := e.control(e.member, `{"power":true,"recorded":{"id":3,"videoFileId":99,"position":0}}`); code != 404 {
		t.Fatalf("ほかの録画のファイルは断る: %d", code)
	}
	if v := e.view(); v.Power || v.Settings.Volume != 50 {
		t.Fatalf("断ったら何も変えない: %+v", v)
	}

	if code, body := e.control(e.member, `{"power":true,"recorded":{"id":3,"videoFileId":31,"position":120}}`); code != 200 {
		t.Fatalf("録画を流す: %d %s", code, body)
	}
	v := e.view()
	if !v.Power || v.ChannelID != 0 || v.Recorded == nil || v.Recorded.ID != 3 || v.Recorded.VideoFileID != 31 ||
		v.Recorded.Name != "ドラマ" || v.Recorded.Position != 120 || v.Operator == nil || v.Operator.DisplayName != "家族" {
		t.Fatalf("録画を流し、選んだ人が視聴者になる: %+v", v)
	}
	// TV から読めるのは流している録画だけ
	access := []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/epg/recorded/3", "", 200},
		{"GET", "/api/epg/videos/31", "", 200},
		{"GET", "/api/epg/videos/31/duration", "", 200},
		{"PUT", "/api/kagami/recorded/3/progress", `{"position":130}`, 204},
		// 副音声は保存していないので 404（TV から読むこと自体はできる）
		{"GET", "/api/kagami/recorded/3/sub-audio", "", 404},
		{"GET", "/api/kagami/recorded/4/sub-audio", "", 401},
		{"GET", "/api/epg/recorded/4", "", 401},
		{"GET", "/api/epg/videos/30", "", 401},
		{"GET", "/api/epg/recorded", "", 401},
		{"PUT", "/api/kagami/recorded/4/progress", `{"position":1}`, 401},
		{"GET", "/api/kagami/recorded/4/comments", "", 401},
		{"GET", "/api/kagami/recorded/3/related", "", 401},
		{"PUT", "/api/kagami/recorded/3/favorite", "", 401},
	}
	for _, a := range access {
		if code, body := e.do(e.tv, a.method, a.path, a.body); code != a.want {
			t.Fatalf("TV から %s %s が %d（期待は %d）: %s", a.method, a.path, code, a.want, body)
		}
	}
	if pos := e.store.Progress(e.view().Operator.ID, 3); pos != 130 {
		t.Fatalf("TV が進めた視聴位置は、選んだ人に付く: %v", pos)
	}
	// 録画を流しているあいだは、データ放送は使えない
	if code, _ := e.control(e.member, `{"datacast":true}`); code != 409 {
		t.Fatalf("録画ではデータ放送を出せない: %d", code)
	}
	// 録画が見られなくても、録画中のチャンネルへは移らない
	e.tunerChannels = `[7]`
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"error","error":"x","channelId":0,"recordedId":3}`); code != 204 {
		t.Fatalf("報告: %d", code)
	}
	time.Sleep(200 * time.Millisecond)
	if v := e.view(); v.Recorded == nil || v.ChannelID != 0 || v.Notice != "" {
		t.Fatalf("録画からは移らない: %+v", v)
	}
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"ended","channelId":0,"recordedId":3}`); code != 204 {
		t.Fatalf("終わりまで流したことを報告できる: %d", code)
	}
	// 同じ録画を選び直したら、TV は開き直す
	before := e.view().Recorded.RequestedAt
	time.Sleep(5 * time.Millisecond)
	if code, _ := e.control(e.admin, play); code != 200 {
		t.Fatalf("選び直す: %d", code)
	}
	if v := e.view(); v.Recorded.RequestedAt == before || v.Recorded.Position != 120 || v.Operator.DisplayName != "pithos" {
		t.Fatalf("選び直したら開き直し、選んだ人が視聴者になる: %+v", v)
	}

	// チャンネルを選ぶとライブに戻り、録画の API は TV から使えなくなる
	if code, _ := e.control(e.member, `{"channelId":5}`); code != 200 {
		t.Fatalf("チャンネルを選ぶ: %d", code)
	}
	if v := e.view(); v.Recorded != nil || v.ChannelID != 5 {
		t.Fatalf("ライブに戻る: %+v", v)
	}
	if code, _ := e.do(e.tv, "GET", "/api/epg/recorded/3", ""); code != 401 {
		t.Fatalf("ライブに戻ったら録画は読めない: %d", code)
	}
	// 消したら録画も消える
	if code, _ := e.control(e.member, `{"recorded":{"id":3,"videoFileId":30,"position":0}}`); code != 200 {
		t.Fatalf("ライブから録画へ: %d", code)
	}
	if code, _ := e.control(e.member, `{"power":false}`); code != 200 {
		t.Fatalf("消す: %d", code)
	}
	if v := e.view(); v.Power || v.Recorded != nil || v.ChannelID != 0 {
		t.Fatalf("消したら録画も消える: %+v", v)
	}
}

// リモコンの再生バー。TV は再生位置を報告し、リモコンはシーク・一時停止・再生・ライブへ戻るを送る
func TestTVTransport(t *testing.T) {
	e := newTVEnv(t)
	e.connect()
	if code, _ := e.control(e.member, `{"transport":{"action":"pause"}}`); code != 409 {
		t.Fatalf("オフのときは操作できない: %d", code)
	}
	if code, _ := e.control(e.member, `{"power":true,"channelId":5}`); code != 200 {
		t.Fatalf("つける: %d", code)
	}
	for _, bad := range []string{
		`{"transport":{"action":"rewind"}}`,
		`{"transport":{"action":"seek"}}`,
		`{"transport":{"action":"pause"},"channelId":9}`,
	} {
		if code, _ := e.control(e.member, bad); code != 400 {
			t.Fatalf("正しくない操作は断る %s: %d", bad, code)
		}
	}
	if code, _ := e.control(e.member, `{"transport":{"action":"seek","wall":1700000000000}}`); code != 200 {
		t.Fatalf("シーク: %d", code)
	}
	first := e.view().Command
	if first == nil || first.Action != "seek" || first.Wall != 1700000000000 || first.Seq < time.Now().Add(-time.Hour).UnixMilli() {
		t.Fatalf("操作は TV に渡り、番号は起動した時刻から数える: %+v", first)
	}
	if code, _ := e.control(e.member, `{"transport":{"action":"pause"}}`); code != 200 {
		t.Fatalf("一時停止: %d", code)
	}
	if c := e.view().Command; c.Action != "pause" || c.Seq <= first.Seq {
		t.Fatalf("操作するたびに番号が増える: %+v", c)
	}

	// 再生位置の報告。区間が多すぎる報告は断る
	ranges := strings.Repeat(`[1,2],`, maxTransportRanges) + `[1,2]`
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"playing","channelId":5,"transport":{"wall":10,"from":0,"to":20,"ranges":[`+ranges+`]}}`); code != 400 {
		t.Fatalf("区間が多すぎる報告は断る: %d", code)
	}
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"playing","channelId":5,"transport":{"wall":10,"from":20,"to":0}}`); code != 400 {
		t.Fatalf("範囲が逆の報告は断る: %d", code)
	}
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"playing","channelId":5,"transport":{"wall":1500,"paused":true,"from":1000,"to":2000,"ranges":[[1000,1800]]}}`); code != 204 {
		t.Fatalf("報告: %d", code)
	}
	time.Sleep(50 * time.Millisecond)
	tr := e.view().Playback.Transport
	if tr == nil || tr.Wall != 1500 || !tr.Paused || tr.From != 1000 || tr.To != 2000 || len(tr.Ranges) != 1 || tr.Age < 50 {
		t.Fatalf("再生位置と、報告からの時間をリモコンに渡す: %+v", tr)
	}
	// 位置を読み直さずに送り直した報告（受信状況が変わったなど）は、TV が数えた古さに server の分を足す
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"playing","channelId":5,"signal":{"packets":1,"errors":0,"idleSeconds":0},"transport":{"wall":1500,"from":1000,"to":2000,"age":3000}}`); code != 204 {
		t.Fatalf("報告: %d", code)
	}
	if tr := e.view().Playback.Transport; tr.Age < 3000 {
		t.Fatalf("送り直した報告で、古さが 0 に戻らない: %+v", tr)
	}
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"playing","channelId":5,"transport":{"wall":1500,"from":1000,"to":2000,"age":-1}}`); code != 400 {
		t.Fatalf("古さが負の報告は断る: %d", code)
	}

	// 録画にはライブの最新がない
	if code, _ := e.control(e.member, `{"recorded":{"id":3,"videoFileId":31,"position":0}}`); code != 200 {
		t.Fatalf("録画を流す: %d", code)
	}
	if code, _ := e.control(e.member, `{"transport":{"action":"live"}}`); code != 409 {
		t.Fatalf("録画ではライブへ戻れない: %d", code)
	}
	if code, _ := e.control(e.member, `{"transport":{"action":"play"}}`); code != 200 {
		t.Fatalf("録画でも再生できる: %d", code)
	}
}

// 音声と画質。音声は流しているものに対して選び、流すものが変わったら主音声に戻す。画質は TV の設定として残す
func TestTVAudioAndQuality(t *testing.T) {
	e := newTVEnv(t)
	e.connect()
	ok := func(body string) {
		t.Helper()
		if code, res := e.control(e.member, body); code != 200 {
			t.Fatalf("%s: %d %s", body, code, res)
		}
	}
	want := func(what, audio, quality string) {
		t.Helper()
		if s := e.view().Settings; s.Audio != audio || s.Quality != quality {
			t.Fatalf("%s: %+v", what, s)
		}
	}
	if code, _ := e.control(e.member, `{"audio":"sub"}`); code != 409 {
		t.Fatalf("オフのときは音声を選べない: %d", code)
	}
	ok(`{"power":true,"channelId":5}`)
	for _, bad := range []string{
		`{"audio":"third"}`,
		`{"audio":"sub","channelId":9}`,
		`{"quality":"` + strings.Repeat("a", 65) + `"}`,
	} {
		if code, _ := e.control(e.member, bad); code != 400 {
			t.Fatalf("正しくない操作は断る %s: %d", bad, code)
		}
	}
	ok(`{"audio":"sub","quality":"720p"}`)
	want("音声と画質を選ぶ", "sub", "720p")
	if v := e.view(); v.Operator == nil || v.Operator.DisplayName != "家族" {
		t.Fatalf("視聴者は変わらない: %+v", v.Operator)
	}
	ok(`{"channelId":5}`)
	want("同じチャンネルなら音声はそのまま", "sub", "720p")
	ok(`{"audio":"main"}`)
	want("主音声に戻す", "", "720p")
	ok(`{"audio":"sub"}`)
	ok(`{"channelId":9}`)
	want("チャンネルを変えたら主音声に戻す", "", "720p")
	ok(`{"audio":"sub"}`)
	ok(`{"recorded":{"id":3,"videoFileId":31,"position":0}}`)
	want("録画に切り替えたら主音声に戻す", "", "720p")
	ok(`{"audio":"sub"}`)
	ok(`{"power":false}`)
	want("消したら主音声に戻し、画質は残す", "", "720p")
	ok(`{"quality":""}`)
	want("既定の画質に戻す", "", "")

	ok(`{"power":true,"channelId":5}`)
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"playing","channelId":5,"quality":"720p","audio":"sub"}`); code != 204 {
		t.Fatalf("報告: %d", code)
	}
	if p := e.view().Playback; p == nil || p.Audio != "sub" || p.Quality != "720p" {
		t.Fatalf("流している音声と画質をリモコンに渡す: %+v", p)
	}
	if code, _ := e.do(e.tv, "POST", "/api/tv/report", `{"status":"playing","channelId":5,"audio":"x"}`); code != 400 {
		t.Fatalf("知らない音声の報告は断る: %d", code)
	}
}

func TestTVPreferences(t *testing.T) {
	e := newTVEnv(t)
	path := "/api/kagami/tvs/" + e.tvID + "/preferences/"
	if v := e.view(); len(v.Preferences) != 0 {
		t.Fatalf("登録したときは既定のまま: %+v", v.Preferences)
	}
	// リモコンを使える人ならだれでも変えられる（TV がつながっていなくても保存できる）
	if code, body := e.do(e.member, "PUT", path+"kagami.player.autoSkipCm", `{"value":"on"}`); code != 204 {
		t.Fatalf("保存: %d %s", code, body)
	}
	if code, body := e.do(e.member, "PUT", path+"kagami.tv.syncDelay", `{"value":"120"}`); code != 204 {
		t.Fatalf("映像の遅れ: %d %s", code, body)
	}
	if code, _ := e.do(e.member, "DELETE", path+"kagami.tv.syncDelay", ""); code != 204 {
		t.Fatalf("映像の遅れを既定に戻す: %d", code)
	}
	bad := []struct{ key, value string }{
		{"kagami.player.autoSkipCm", "yes"},
		// TV の画面に効かない項目は保存しない
		{"kagami.theme", "dark"},
		{"kagami.unknown", "on"},
		{"kagami.player.cmEffect", `{"volume":101}`},
		{"kagami.tv.syncDelay", "1.5"},
		{"kagami.tv.syncDelay", "5000"},
	}
	for _, b := range bad {
		if code, _ := e.do(e.member, "PUT", path+b.key, `{"value":`+strconv.Quote(b.value)+`}`); code != 400 {
			t.Fatalf("%s=%s は断る: %d", b.key, b.value, code)
		}
	}
	if code, _ := e.do(e.member, "PUT", "/api/kagami/tvs/nope/preferences/kagami.player.clock", `{"value":"on"}`); code != 404 {
		t.Fatalf("ない TV: %d", code)
	}
	// TV 自身にも届く
	code, body := e.do(e.tv, "GET", "/api/tv/self", "")
	if code != 200 || !strings.Contains(body, `"kagami.player.autoSkipCm":"on"`) {
		t.Fatalf("TV に届く: %d %s", code, body)
	}
	if code, _ := e.do(e.member, "DELETE", path+"kagami.player.autoSkipCm", ""); code != 204 {
		t.Fatalf("既定に戻す: %d", code)
	}
	if v := e.view(); len(v.Preferences) != 0 {
		t.Fatalf("既定に戻した: %+v", v.Preferences)
	}
	// TV からは変えられない
	if code, _ := e.do(e.tv, "PUT", path+"kagami.player.clock", `{"value":"on"}`); code != 401 {
		t.Fatalf("TV からは変えられない: %d", code)
	}
}

// 同じコードで同時に登録しても、TV を作るのは 1 つだけ。押さえた登録待ちは、TV を作る間に期限が切れない
func TestPairingLimitPerClient(t *testing.T) {
	var h tvHub
	h.init()
	now := time.Now()
	start := func(client string, at time.Time) *tvPairing {
		t.Helper()
		_, p, err := h.newPairing(client, at)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	living := start("192.0.2.1", now)
	claimed := start("192.0.2.2", now)
	h.claimPairing(claimed.code, now)
	oldest := start("192.0.2.2", now)
	var last *tvPairing
	for i := range maxTVPairingPerClient {
		last = start("192.0.2.2", now.Add(time.Duration(i+1)*time.Second))
	}
	waiting := map[*tvPairing]bool{}
	for _, p := range h.pairings {
		waiting[p] = true
	}
	if !waiting[living] || !waiting[claimed] || !waiting[last] || waiting[oldest] || len(waiting) != maxTVPairingPerClient+2 {
		t.Fatalf("同じ端末の、登録し始めていない古いものだけを取り消す: %d", len(waiting))
	}
}

// ログアウトしたら、つないだままの SSE に TV の状態を送らない
func TestTVEventsEndAfterLogout(t *testing.T) {
	e := newTVEnv(t)
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/kagami/tvs/events", nil)
	res, err := e.member.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewReader(res.Body)
	if line, err := lines.ReadString('\n'); err != nil || !strings.HasPrefix(line, "data: ") {
		t.Fatalf("最初に状態を送る: %q %v", line, err)
	}
	if code, body := e.do(e.member, "POST", "/api/auth/logout", ""); code != 204 {
		t.Fatalf("ログアウト: %d %s", code, body)
	}
	if code, body := e.do(e.admin, "PATCH", "/api/kagami/tvs/"+e.tvID, `{"name":"寝室"}`); code != 204 {
		t.Fatalf("名前の変更: %d %s", code, body)
	}
	if rest, err := io.ReadAll(lines); err != nil || strings.Contains(string(rest), "data: ") {
		t.Fatalf("ログアウトしたあとに送った: %q %v", rest, err)
	}
}

func TestClaimPairingOnce(t *testing.T) {
	var h tvHub
	h.init()
	now := time.Now()
	_, p, err := h.newPairing("192.0.2.1", now)
	if err != nil {
		t.Fatal(err)
	}
	almostExpired := now.Add(tvPairingTTL - time.Second)
	if got := h.claimPairing(p.code, almostExpired); got != p {
		t.Fatalf("最初の登録は押さえられる: %v", got)
	}
	if got := h.claimPairing(p.code, almostExpired); got != nil {
		t.Fatal("同じコードは 2 回押さえられない")
	}
	if !p.expires.After(now.Add(tvPairingTTL)) {
		t.Fatalf("押さえたら期限を延ばす: %v", p.expires)
	}
}
