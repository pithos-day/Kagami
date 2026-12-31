package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// thumbnailBackend は EPGStation と transcoder の代わり
type thumbnailBackend struct {
	mu sync.Mutex
	// チューナーの数
	total int
	// チャンネル ID → /snapshot が返すステータス（なければ 200）
	status map[int64]int
	// チャンネル ID → 放送中の番組の開始時刻（ミリ秒）
	onAir map[int64]int64
	// 放送休止の番組を載せているチャンネル
	offAir map[int64]bool
	// /snapshot に来たチャンネル（順）と、最後の spare
	taken []int64
	spare string
}

func (b *thumbnailBackend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case r.URL.Path == "/api/channels":
		// 10・20 が本チャンネル、11 は 10 のサブチャンネル、12 はワンセグ
		io.WriteString(w, `[
			{"id":10,"serviceId":1024,"channelType":"GR","channel":"27","type":1},
			{"id":11,"serviceId":1025,"channelType":"GR","channel":"27","type":1},
			{"id":12,"serviceId":1408,"channelType":"GR","channel":"27","type":192},
			{"id":20,"serviceId":1032,"channelType":"GR","channel":"26","type":1}
		]`)
	case r.URL.Path == "/api/schedules/broadcasting":
		items := []string{}
		for id, startAt := range b.onAir {
			name := "ニュース"
			if b.offAir[id] {
				name = "放送休止"
			}
			items = append(items, fmt.Sprintf(`{"channel":{"id":%d},"programs":[{"name":%q,"startAt":%d,"endAt":%d}]}`, id, name, startAt, startAt+3600_000))
		}
		io.WriteString(w, "["+strings.Join(items, ",")+"]")
	case r.URL.Path == "/api/play/tuners":
		fmt.Fprintf(w, `{"total":%d,"free":%d}`, b.total, b.total)
	case strings.HasPrefix(r.URL.Path, "/snapshot/"):
		var id int64
		fmt.Sscan(strings.TrimPrefix(r.URL.Path, "/snapshot/"), &id)
		b.taken = append(b.taken, id)
		b.spare = r.URL.Query().Get("spare")
		w.Header().Set("X-Kagami-Tuner", "T%201")
		w.Header().Set("X-Kagami-Packets", "1000")
		w.Header().Set("X-Kagami-Errors", "0")
		if code, ok := b.status[id]; ok {
			w.WriteHeader(code)
			return
		}
		w.Header().Set("X-Kagami-CN", "21.50")
		fmt.Fprintf(w, "jpeg-%d-%d", id, len(b.taken))
	default:
		http.NotFound(w, r)
	}
}

func (b *thumbnailBackend) takenChannels() []int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.taken)
}

func newThumbnailKeeper(t *testing.T, b *thumbnailBackend) (*liveThumbnailKeeper, *store.Store, *time.Time) {
	t.Helper()
	backend := httptest.NewServer(b)
	t.Cleanup(backend.Close)
	u, _ := url.Parse(backend.URL)
	s := newTestStore(t)
	cfg := Config{EPGStationURL: u, TranscoderURL: u, LiveThumbnails: NewLiveThumbnails(), Logger: slog.New(slog.DiscardHandler)}
	k := newLiveThumbnailKeeper(cfg, s)
	now := time.UnixMilli(1_000_000_000)
	k.now = func() time.Time { return now }
	return k, s, &now
}

func TestLiveThumbnailKeeperRotatesMainChannels(t *testing.T) {
	b := &thumbnailBackend{total: 4, onAir: map[int64]int64{10: 0, 11: 0, 20: 0}}
	k, _, now := newThumbnailKeeper(t, b)
	ctx := context.Background()
	step := func() {
		t.Helper()
		if err := k.step(ctx); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(liveThumbnailTick)
	}

	// 本チャンネルだけを 1 回ずつ取る（サブチャンネルとワンセグは取らない）
	for range 5 {
		step()
	}
	// auto では、取っている間も 1 本は空けておくよう頼む
	if got := b.takenChannels(); !slices.Equal(got, []int64{10, 20}) || b.spare != "1" {
		t.Fatalf("1 周目: %v spare=%s", got, b.spare)
	}
	if list := k.cache.list(*now); len(list) != 2 || list[0].ChannelID != 10 || list[0].At != 1_000_000_000 {
		t.Fatalf("一覧: %+v", list)
	}
	// transcoder が返した受信状況を、チャンネルとチューナーの組ごとに覚える
	if got := k.cache.reception.samples(*now); len(got) != 2 || !got[0].OK || got[0].Tuner != "T 1" || got[0].CN == nil || *got[0].CN != 21.5 || got[0].Packets != 1000 {
		t.Fatalf("受信状況: %+v", got)
	}

	// 間隔が過ぎたら、古い順に取り直す
	*now = time.UnixMilli(1_000_000_000).Add(liveThumbnailInterval)
	step()
	step()
	if got := b.takenChannels(); !slices.Equal(got, []int64{10, 20, 10, 20}) {
		t.Fatalf("2 周目: %v", got)
	}

	// 番組が変わったチャンネルは、始まって少したった時刻に、間隔を待たずに取り直す（画面に出す 1 枚）
	b.mu.Lock()
	b.onAir[20] = now.UnixMilli()
	b.mu.Unlock()
	*now = now.Add(liveThumbnailOnAirTTL)
	step()
	if got := b.takenChannels(); len(got) != 4 {
		t.Fatalf("番組が変わった直後は、間隔どおりにしか取らない: %v", got)
	}
	// 取った直後に、その時刻が来る
	*now = time.UnixMilli(b.onAir[20]).Add(liveThumbnailSettle - 5*time.Second)
	step()
	step()
	*now = time.UnixMilli(b.onAir[20]).Add(liveThumbnailSettle)
	step()
	if got := b.takenChannels(); !slices.Equal(got[len(got)-2:], []int64{20, 20}) {
		t.Fatalf("番組が始まって少したったとき: %v", got)
	}

	// 放送が終わったチャンネルのものは捨てて、取りに行かない
	b.mu.Lock()
	delete(b.onAir, 10)
	b.mu.Unlock()
	*now = now.Add(liveThumbnailInterval)
	step()
	step()
	if list := k.cache.list(*now); len(list) != 1 || list[0].ChannelID != 20 {
		t.Fatalf("放送が終わったあとの一覧: %+v", list)
	}
	if got := b.takenChannels(); got[len(got)-1] != 20 || slices.Contains(got[len(got)-1:], 10) {
		t.Fatalf("放送が終わったあと: %v", got)
	}
}

func TestLiveThumbnailKeeperModes(t *testing.T) {
	b := &thumbnailBackend{total: 1, onAir: map[int64]int64{10: 0}}
	k, s, now := newThumbnailKeeper(t, b)
	ctx := context.Background()

	// auto ではチューナーが 1 本なら集めない
	if err := k.step(ctx); err != nil || len(b.takenChannels()) != 0 {
		t.Fatalf("auto・1 本: %v %v", err, b.takenChannels())
	}
	// on なら 1 本でも集める（設定はすぐ効くが、足りなかったチャンネルは間をあけて試し直す）
	if err := s.SetLiveThumbnails(store.LiveThumbnailsOn); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(liveThumbnailRetry)
	if err := k.step(ctx); err != nil || len(b.takenChannels()) != 1 || b.spare != "0" {
		t.Fatalf("on・1 本: %v %v spare=%s", err, b.takenChannels(), b.spare)
	}
	// off にしたら、集めてあるものも捨てる
	if err := s.SetLiveThumbnails(store.LiveThumbnailsOff); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(liveThumbnailInterval)
	if err := k.step(ctx); err != nil || len(b.takenChannels()) != 1 || len(k.cache.list(*now)) != 0 {
		t.Fatalf("off: %v %v %+v", err, b.takenChannels(), k.cache.list(*now))
	}
}

func TestLiveThumbnailKeeperBacksOff(t *testing.T) {
	b := &thumbnailBackend{total: 4, onAir: map[int64]int64{10: 0, 20: 0},
		status: map[int64]int{10: http.StatusServiceUnavailable, 20: http.StatusBadGateway}}
	k, _, now := newThumbnailKeeper(t, b)
	ctx := context.Background()
	for range 4 {
		if err := k.step(ctx); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(liveThumbnailTick)
	}
	// どちらも 1 回ずつ試して、待つ
	if got := b.takenChannels(); !slices.Equal(got, []int64{10, 20}) {
		t.Fatalf("取れなかったあと: %v", got)
	}
	// チューナーを使えなかっただけのとき（503）は受信状況に数えず、映像が届かなかったとき（502）だけ数える
	if got := k.cache.reception.samples(*now); len(got) != 1 || got[0].ChannelID != 20 || got[0].OK || got[0].Tuner != "T 1" {
		t.Fatalf("受信状況: %+v", got)
	}
	// チューナーを使えなかったチャンネルは少し待てば試し直し、取れなかったチャンネルは長く待つ
	*now = now.Add(liveThumbnailBusyRetry)
	_ = k.step(ctx)
	_ = k.step(ctx)
	if got := b.takenChannels(); !slices.Equal(got, []int64{10, 20, 10}) {
		t.Fatalf("少し待ったあと: %v", got)
	}
	*now = now.Add(liveThumbnailRetry)
	_ = k.step(ctx)
	_ = k.step(ctx)
	if got := b.takenChannels(); !slices.Contains(got[3:], 20) {
		t.Fatalf("長く待ったあと: %v", got)
	}
}

func TestLiveThumbnailKeeperSkipsOffAir(t *testing.T) {
	// 番組表に「放送休止」を載せているチャンネルは、電波が止まっているので取りに行かない
	b := &thumbnailBackend{total: 4, onAir: map[int64]int64{10: 0, 20: 0}, offAir: map[int64]bool{20: true}}
	k, _, now := newThumbnailKeeper(t, b)
	for range 3 {
		if err := k.step(context.Background()); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(liveThumbnailTick)
	}
	if got := b.takenChannels(); !slices.Equal(got, []int64{10}) {
		t.Fatalf("放送休止のチャンネル: %v", got)
	}
}

func TestOnAirNow(t *testing.T) {
	programs := []onAirProgram{{StartAt: 200, EndAt: 300}, {StartAt: 100, EndAt: 200}}
	for _, c := range []struct {
		now, want int64
	}{{150, 100}, {250, 200}, {350, 200}, {50, 100}} {
		if got, ok := onAirNow(programs, c.now); !ok || got.StartAt != c.want {
			t.Errorf("now=%d: %+v %v", c.now, got, ok)
		}
	}
	if _, ok := onAirNow(nil, 100); ok {
		t.Error("番組がなければ放送していない")
	}
}

func TestLiveThumbnailAPI(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:1")
	s := newTestStore(t)
	e := &env{t: t, store: s}
	thumbs := NewLiveThumbnails()
	cfg := Config{EPGStationURL: u, TranscoderURL: u, LiveThumbnails: thumbs, Logger: slog.New(slog.DiscardHandler)}
	e.srv = serveTest(t, cfg, s)
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	if _, err := s.CreateUser("member", "password1", store.Member); err != nil {
		t.Fatal(err)
	}
	member := e.login("member", "password1")

	at := time.Now().Add(-time.Minute)
	thumbs.put(10, liveThumbnail{jpeg: []byte("jpeg"), at: at})
	thumbs.put(20, liveThumbnail{jpeg: []byte("old"), at: at.Add(-liveThumbnailMaxAge)})
	// 古すぎるものは一覧に出さない
	want := fmt.Sprintf(`{"reception":[],"thumbnails":[{"channelId":10,"at":%d}]}`, at.UnixMilli())
	if code, body := e.do(member, "GET", "/api/kagami/live-thumbnails", ""); code != 200 || strings.TrimSpace(body) != want {
		t.Fatalf("一覧: %d %s", code, body)
	}
	if code, body := e.do(member, "GET", "/api/kagami/live-thumbnails/10", ""); code != 200 || body != "jpeg" {
		t.Fatalf("画像: %d %s", code, body)
	}
	if code, _ := e.do(member, "GET", "/api/kagami/live-thumbnails/30", ""); code != 404 {
		t.Fatalf("ないチャンネル: %d", code)
	}
	if code, _ := e.do(e.client(), "GET", "/api/kagami/live-thumbnails", ""); code != 401 {
		t.Fatalf("ログインしていないとき: %d", code)
	}

	// 受信が続けて悪いチャンネルは一覧に付ける。組ごとの表は管理者だけが読める
	cn := 15.2
	for range receptionStreak {
		thumbs.reception.record(receptionSample{ChannelID: 10, At: at.UnixMilli(), OK: true, Tuner: "T1", CN: &cn, Packets: 1000})
	}
	if code, body := e.do(member, "GET", "/api/kagami/live-thumbnails", ""); code != 200 ||
		!strings.Contains(body, `"reception":[{"channelId":10,"level":"bad","reason":"cn","tuner":"T1","cn":15.2,`) {
		t.Fatalf("受信が悪いチャンネル: %d %s", code, body)
	}
	if code, _ := e.do(member, "GET", "/api/kagami/reception", ""); code != 403 {
		t.Fatalf("一般ユーザーは組ごとの表を読めない: %d", code)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/reception", ""); code != 200 || !strings.Contains(body, `"tuner":"T1","cn":15.2`) {
		t.Fatalf("組ごとの表: %d %s", code, body)
	}

	// 設定は管理者だけが読み書きできる
	if code, _ := e.do(member, "GET", "/api/kagami/live-thumbnail-settings", ""); code != 403 {
		t.Fatalf("一般ユーザーは読めない: %d", code)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/live-thumbnail-settings", ""); code != 200 || !strings.Contains(body, `"mode":"auto"`) {
		t.Fatalf("既定は auto: %d %s", code, body)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/live-thumbnail-settings", `{"mode":"sometimes"}`); code != 400 {
		t.Fatalf("知らない値は断る: %d", code)
	}
	if code, body := e.do(admin, "PUT", "/api/kagami/live-thumbnail-settings", `{"mode":"off"}`); code != 200 || !strings.Contains(body, `"mode":"off"`) {
		t.Fatalf("off にする: %d %s", code, body)
	}
}

// 地上波のサブチャンネルとワンセグは除き、BS/CS は同じ物理チャンネルに同居する局をどれも残す
func TestMainChannelIDs(t *testing.T) {
	got := mainChannelIDs([]epgChannel{
		{ID: 11, ServiceID: 1025, ChannelType: "GR", Channel: "27", Type: 1},
		{ID: 10, ServiceID: 1024, ChannelType: "GR", Channel: "27", Type: 1},
		{ID: 12, ServiceID: 1408, ChannelType: "GR", Channel: "27", Type: 192},
		{ID: 30, ServiceID: 151, ChannelType: "BS", Channel: "BS01_0", Type: 1},
		{ID: 31, ServiceID: 161, ChannelType: "BS", Channel: "BS01_0", Type: 1},
		{ID: 32, ServiceID: 700, ChannelType: "BS", Channel: "BS01_0", Type: 192},
	})
	if want := []int64{10, 30, 31}; !slices.Equal(got, want) {
		t.Fatalf("本チャンネル: %v（期待 %v）", got, want)
	}
}
