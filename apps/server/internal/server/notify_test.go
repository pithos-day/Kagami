package server

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

type pushTransport func(*http.Request) (*http.Response, error)

func (f pushTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// browserKeys はブラウザの代わりに作った購読の鍵
func browserKeys(t *testing.T) (p256dh, auth string) {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(make([]byte, 16))
}

// notifyEnv は予約と録画を変えられる EPGStation と、届いた通知を数える push サービス
type notifyEnv struct {
	t        *testing.T
	srv      *Server
	watch    recordingWatch
	reserves []notifyReserve
	recorded []notifyRecorded
	down     bool
	// sent は通知が届いた端末（admin / family）
	sent          []string
	admin, member store.User
}

func newNotifyEnv(t *testing.T) *notifyEnv {
	e := &notifyEnv{t: t}
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if e.down {
			w.WriteHeader(502)
			return
		}
		switch r.URL.Path {
		case "/api/reserves":
			json.NewEncoder(w).Encode(map[string]any{"reserves": e.reserves})
		case "/api/recorded":
			json.NewEncoder(w).Encode(map[string]any{"records": slices.DeleteFunc(slices.Clone(e.recorded), func(r notifyRecorded) bool { return r.IsRecording })})
		case "/api/recording":
			json.NewEncoder(w).Encode(map[string]any{"records": slices.DeleteFunc(slices.Clone(e.recorded), func(r notifyRecorded) bool { return !r.IsRecording })})
		}
	}))
	t.Cleanup(epg.Close)
	u, _ := url.Parse(epg.URL)
	s := newTestStore(t)
	e.admin, _ = s.Setup("admin", "password1")
	e.member, _ = s.CreateUser("family", "password1", store.Member)
	for _, x := range []store.User{e.admin, e.member} {
		p256dh, auth := browserKeys(t)
		if err := s.SetPushSubscription(store.PushSubscription{UserID: x.ID, Endpoint: "https://fcm.googleapis.com/" + x.Name, P256dh: p256dh, Auth: auth}, "token"); err != nil {
			t.Fatal(err)
		}
	}
	e.srv = &Server{store: s, client: &http.Client{}, cfg: Config{
		EPGStationURL: u, Logger: slog.New(slog.DiscardHandler), CanceledReserves: &CanceledReserves{},
		PushClient: &http.Client{Transport: pushTransport(func(r *http.Request) (*http.Response, error) {
			e.sent = append(e.sent, strings.TrimPrefix(r.URL.Path, "/"))
			return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(""))}, nil
		})},
	}}
	return e
}

var notifyStart = time.Date(2026, 12, 30, 20, 0, 0, 0, time.Local)

// at は放送の開始から min 分の時刻で 1 回見て、届いた通知を返す
func (e *notifyEnv) at(min float64) []string {
	e.t.Helper()
	e.sent = nil
	err := e.srv.stepNotifications(context.Background(), &e.watch, notifyStart.Add(time.Duration(min*float64(time.Minute))))
	if err != nil && !e.down {
		e.t.Fatal(err)
	}
	slices.Sort(e.sent)
	return e.sent
}

func (e *notifyEnv) want(min float64, sent ...string) {
	e.t.Helper()
	if got := e.at(min); !slices.Equal(got, sent) {
		e.t.Fatalf("%v 分: 届いた通知 %v（期待 %v）", min, got, sent)
	}
}

func reserveAt(id int64) notifyReserve {
	return notifyReserve{ID: id, ChannelID: 1, Name: "ドラマ", StartAt: notifyStart.UnixMilli(), EndAt: notifyStart.Add(time.Hour).UnixMilli()}
}

func recordingOf(id int64, recording bool) notifyRecorded {
	return notifyRecorded{ID: id, ChannelID: 1, StartAt: notifyStart.UnixMilli(), IsRecording: recording}
}

func TestNotifyRecordingNeverStarted(t *testing.T) {
	e := newNotifyEnv(t)
	e.reserves = []notifyReserve{reserveAt(1)}
	e.srv.store.SetReserveOwner(1, e.member.ID)
	e.want(-5)
	e.want(-0.3)
	// 受信を始められず、EPGStation が予約を消した
	e.reserves = nil
	e.want(0.3)
	e.want(2.1, "admin", "family")
	e.want(2.6)
}

func TestNotifyRuleReserveSkippedByFailure(t *testing.T) {
	e := newNotifyEnv(t)
	rule := int64(9)
	r := reserveAt(1)
	r.RuleID = &rule
	e.reserves = []notifyReserve{r}
	e.want(-1)
	// ルールの予約は、失敗すると除外になる。予約した人が分からなければ管理者だけに知らせる
	r.IsSkip = true
	e.reserves = []notifyReserve{r}
	e.want(0.2)
	e.want(2.1, "admin")
}

func TestNotifyRecordingSucceeded(t *testing.T) {
	e := newNotifyEnv(t)
	e.reserves = []notifyReserve{reserveAt(1)}
	e.want(-1)
	e.recorded = []notifyRecorded{recordingOf(5, true)}
	e.want(2.1)
	e.want(30)
	// 番組が早く終わって、予約も消えた
	e.recorded = []notifyRecorded{recordingOf(5, false)}
	e.reserves = nil
	e.want(40)
	e.want(41)
	e.want(62)
	if len(e.watch.reserves) != 0 {
		t.Fatalf("終わったら見張らない: %v", e.watch.reserves)
	}
}

func TestNotifyInterruptedRecording(t *testing.T) {
	e := newNotifyEnv(t)
	e.reserves = []notifyReserve{reserveAt(1)}
	e.recorded = []notifyRecorded{recordingOf(5, true)}
	e.want(-1)
	e.want(3)
	e.recorded = []notifyRecorded{recordingOf(5, false), recordingOf(6, true)}
	e.want(20, "admin")
	// まだ録画中でも、同じことは 1 回だけ
	e.want(21)
}

func TestNotifySameSlotReserves(t *testing.T) {
	e := newNotifyEnv(t)
	// 番組の予約と時刻指定の予約で同じ番組を 2 本録っているのは、途切れたのではない
	e.reserves = []notifyReserve{reserveAt(1), reserveAt(2)}
	e.recorded = []notifyRecorded{recordingOf(5, true), recordingOf(6, true)}
	e.want(-1)
	e.want(3)
	e.want(30)
}

func TestNotifyCanceled(t *testing.T) {
	e := newNotifyEnv(t)
	// 始まる前に消えたのは、だれかが取り消した
	e.reserves = []notifyReserve{reserveAt(1)}
	e.want(-5)
	e.reserves = nil
	e.want(-1)
	e.want(3)
	// 始まる直前や録画中に Kagami から取り消した
	e.reserves = []notifyReserve{reserveAt(2)}
	e.want(-0.2)
	e.reserves = nil
	e.srv.cfg.CanceledReserves.add(2, notifyStart)
	e.want(3)
}

// 除外したあとに解除した予約は、また録画するので失敗を知らせる
func TestNotifyFailureAfterUnskip(t *testing.T) {
	e := newNotifyEnv(t)
	e.reserves = []notifyReserve{reserveAt(1)}
	e.srv.rememberCanceled("/api/reserves/1")
	e.want(-1)
	e.srv.rememberCanceled("/api/reserves/1/skip")
	e.want(-0.2)
	e.reserves = nil
	e.want(3, "admin")
}

func TestNotifyEPGStationOutage(t *testing.T) {
	e := newNotifyEnv(t)
	e.reserves = []notifyReserve{reserveAt(1)}
	e.recorded = []notifyRecorded{recordingOf(5, true)}
	e.want(-1)
	e.want(3)
	e.down = true
	e.want(10)
	// 起動し直すと、そこまでを録画済みにして、続きは録らない
	e.down = false
	e.recorded, e.reserves = []notifyRecorded{recordingOf(5, false)}, nil
	e.want(12)
	e.want(12.5, "admin")
	e.want(13)

	// 放送の間ずっと止まっていた
	e = newNotifyEnv(t)
	e.reserves = []notifyReserve{reserveAt(1)}
	e.want(-1)
	e.down = true
	e.want(30)
	e.down, e.reserves = false, nil
	e.want(90, "admin")
}

func TestNotifyConflicts(t *testing.T) {
	e := newNotifyEnv(t)
	a, b := reserveAt(1), reserveAt(2)
	a.IsConflict, b.IsConflict = true, true
	e.reserves = []notifyReserve{a, b}
	e.srv.store.SetReserveOwner(2, e.member.ID)
	// 管理者には 1 つにまとめ、一般ユーザーには自分の分だけ
	e.want(-600, "admin", "family")
	e.want(-599)
	n := conflictNotification([]notifyReserve{a, b, a, b, a})
	if !strings.Contains(n.Body, "ドラマ　12/30(水) 20:00〜21:00") || !strings.HasSuffix(n.Body, "ほか 2 件") {
		t.Fatalf("中身: %q", n.Body)
	}
}

func TestNotifyKindsOff(t *testing.T) {
	e := newNotifyEnv(t)
	if err := e.srv.store.SetPreference(e.admin.ID, "kagami.notifications", `{"conflict":false}`); err != nil {
		t.Fatal(err)
	}
	r := reserveAt(1)
	r.IsConflict = true
	e.reserves = []notifyReserve{r}
	e.want(-5)
	e.reserves = nil
	e.want(0.1)
	e.want(3, "admin")
}

func TestNotifyStorageLimit(t *testing.T) {
	e := newNotifyEnv(t)
	step := func(isOver bool, want int) {
		t.Helper()
		e.sent = nil
		if err := e.srv.notifyStorageLimit(context.Background(), store.LimitWarn, isOver); err != nil || len(e.sent) != want {
			t.Fatalf("届いた通知 %v（期待 %d 件）: %v", e.sent, want, err)
		}
	}
	step(false, 0)
	step(true, 1)
	step(true, 0)
	step(false, 0)
	step(true, 1)
}

func TestPushAPI(t *testing.T) {
	status := 201
	var sent []string
	e := newEnvWith(t, func(c *Config) {
		c.PushClient = &http.Client{Transport: pushTransport(func(r *http.Request) (*http.Response, error) {
			sent = append(sent, r.URL.String())
			return &http.Response{StatusCode: status, Status: fmt.Sprint(status), Body: io.NopCloser(strings.NewReader(""))}, nil
		})}
	})
	anon := e.client()
	if code, _ := e.do(anon, "GET", "/api/kagami/push", ""); code != 401 {
		t.Fatalf("ログインが要る: %d", code)
	}
	e.do(anon, "POST", "/api/auth/setup", `{"name":"admin","password":"password1"}`)
	c := e.login("admin", "password1")
	code, first := e.do(c, "GET", "/api/kagami/push", "")
	if _, again := e.do(c, "GET", "/api/kagami/push", ""); code != 200 || first != again || !strings.Contains(first, `"endpoints":[]`) {
		t.Fatalf("鍵は変わらない: %d %s %s", code, first, again)
	}
	p256dh, auth := browserKeys(t)
	sub := func(endpoint string) string {
		return fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":%q,"auth":%q}}`, endpoint, p256dh, auth)
	}
	if code, _ := e.do(c, "PUT", "/api/kagami/push/subscription", sub("http://192.168.1.10:8888/api/reserves")); code != 400 {
		t.Fatalf("push サービス以外には送らない: %d", code)
	}
	const endpoint = "https://fcm.googleapis.com/fcm/send/a"
	if code, body := e.do(c, "PUT", "/api/kagami/push/subscription", sub(endpoint)); code != 204 {
		t.Fatalf("登録: %d %s", code, body)
	}
	if _, body := e.do(c, "GET", "/api/kagami/push", ""); !strings.Contains(body, endpoint) {
		t.Fatalf("登録した端末: %s", body)
	}
	target := fmt.Sprintf(`{"endpoint":%q}`, endpoint)
	if code, body := e.do(c, "POST", "/api/kagami/push/test", target); code != 204 || len(sent) != 1 || sent[0] != endpoint {
		t.Fatalf("試しに送る: %d %s %v", code, body, sent)
	}
	if code, _ := e.do(c, "POST", "/api/kagami/push/test", `{"endpoint":"https://fcm.googleapis.com/other"}`); code != 404 || len(sent) != 1 {
		t.Fatalf("登録していない端末には送らない: %d", code)
	}
	status = 410
	if code, _ := e.do(c, "POST", "/api/kagami/push/test", target); code != 410 {
		t.Fatalf("無効になった端末: %d", code)
	}
	if _, body := e.do(c, "GET", "/api/kagami/push", ""); strings.Contains(body, endpoint) {
		t.Fatalf("無効になった端末は消す: %s", body)
	}
	e.do(c, "PUT", "/api/kagami/push/subscription", sub(endpoint))
	if code, _ := e.do(c, "DELETE", "/api/kagami/push/subscription", target); code != 204 {
		t.Fatalf("消す: %d", code)
	}
	if _, body := e.do(c, "GET", "/api/kagami/push", ""); strings.Contains(body, endpoint) {
		t.Fatalf("消したあと: %s", body)
	}
}
