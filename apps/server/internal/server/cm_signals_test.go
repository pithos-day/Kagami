package server

import (
	"bufio"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// fakeCMBackend は、CM の区間のテスト用の EPGStation と transcoder（1 つのサーバーで兼ねる）。
// 録画 5 は HTB の 30 分の番組で、ファイル 9 は番組の頭から、12 は終わりの 10 分だけ録れていて、13 はまだ検出していない。
// 録画 6 は NHK。聞かれたことをフィールドに残す
type fakeCMBackend struct {
	url *url.URL
	// durationAsked は長さを聞かれたファイル、recordedQueries は録画の CM の区間を聞かれたファイルとクエリ
	durationAsked   []string
	recordedQueries []string
	// analyzed は、ほかの /cm/ のパス（NHK を渡していないかを見る）
	analyzed []string
	// liveQuery・eventsQuery は、ライブの CM の区間と SSE を聞かれたときのクエリ
	liveQuery   string
	eventsQuery string
	// release を閉じると、SSE の 2 つ目を送る
	release chan struct{}
}

func newFakeCMBackend(t *testing.T) *fakeCMBackend {
	t.Helper()
	f := &fakeCMBackend{release: make(chan struct{})}
	backend := http.NewServeMux()
	backend.HandleFunc("GET /api/recorded/5", func(w http.ResponseWriter, r *http.Request) {
		// 本物の EPGStation と同じく、isHalfWidth がなければ断る
		if r.URL.Query().Get("isHalfWidth") == "" {
			http.Error(w, `{"status":400}`, http.StatusBadRequest)
			return
		}
		// 番組は 30 分。9 は番組の頭から録れたファイル、12 は終わりの 10 分だけ録れたファイル、13 はまだ検出していないファイル
		_, _ = w.Write([]byte(`{"id":5,"channelId":3269104120,"name":"JNNニュース[字]","startAt":1000000,"endAt":2800000,"videoFiles":[{"id":9},{"id":12},{"id":13}]}`))
	})
	durations := map[string]string{"9": "1805", "12": "600"}
	backend.HandleFunc("GET /api/videos/{id}/duration", func(w http.ResponseWriter, r *http.Request) {
		f.durationAsked = append(f.durationAsked, r.PathValue("id"))
		_, _ = w.Write([]byte(`{"duration":` + durations[r.PathValue("id")] + `}`))
	})
	backend.HandleFunc("GET /cm/recorded/{id}/ranges", func(w http.ResponseWriter, r *http.Request) {
		f.recordedQueries = append(f.recordedQueries, r.PathValue("id")+"?"+r.URL.RawQuery)
		switch {
		case r.PathValue("id") == "13" && len(f.recordedQueries) == 1:
			_, _ = w.Write([]byte(`{"state":"pending"}`))
		case r.URL.Query().Has("duration"):
			_, _ = w.Write([]byte(`{"state":"ready","ranges":[[1,2]]}`))
		default:
			_, _ = w.Write([]byte(`{"state":"ready"}`))
		}
	})
	backend.HandleFunc("GET /api/recorded/6", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":6,"channelId":3259310248,"name":"NHKニュース","videoFiles":[{"id":11}]}`))
	})
	backend.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":3269104120,"halfWidthName":"HTB"},{"id":3,"halfWidthName":"HBC"},{"id":3259310248,"halfWidthName":"NHKEテレ1札幌"}]`))
	})
	backend.HandleFunc("GET /cm/", func(w http.ResponseWriter, r *http.Request) {
		f.analyzed = append(f.analyzed, r.URL.Path)
		http.NotFound(w, r)
	})
	backend.HandleFunc("GET /cm/live/3/ranges", func(w http.ResponseWriter, r *http.Request) {
		f.liveQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"ranges":[],"covered":[],"pending":true}`))
	})
	backend.HandleFunc("GET /cm/live/3/events", func(w http.ResponseWriter, r *http.Request) {
		f.eventsQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"ranges\":[],\"pending\":false}\n\n"))
		http.NewResponseController(w).Flush()
		<-f.release
		_, _ = w.Write([]byte("data: {\"ranges\":[[1,2]],\"pending\":false}\n\n"))
	})
	fake := httptest.NewServer(backend)
	t.Cleanup(fake.Close)
	f.url, _ = url.Parse(fake.URL)
	return f
}

// TestCMSignals は、録画のファイルとライブの CM の区間を、
// transcoder から返すことを確かめる。
// NHK（CM が流れない）は解析させない
func TestCMSignals(t *testing.T) {
	f := newFakeCMBackend(t)

	s := newTestStore(t)
	e := &env{t: t, store: s}
	e.srv = serveTest(t, Config{EPGStationURL: f.url, TranscoderURL: f.url, Logger: slog.New(slog.DiscardHandler)}, s)
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}

	if err := s.SetCMSettings(store.CMSettings{UseUnjudged: false, MinPrograms: 3, HarvestParallel: 1, HarvestThreads: 1}); err != nil {
		t.Fatal(err)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/recorded/5/cm?videoFileId=9", ""); code != 200 || !strings.Contains(body, `"ranges":[[1,2]]`) {
		t.Fatalf("録画の CM の区間を返す: %d %s", code, body)
	}
	// 局のウォーターマークの型を選ぶチャンネルと、ファイルの長さ・番組の途中から録れたかは server が足す
	if want := []string{"9?channelId=3269104120", "9?channelId=3269104120&duration=1805&lateStart=false"}; !slices.Equal(f.recordedQueries, want) {
		t.Fatalf("transcoder に渡すクエリ: %v", f.recordedQueries)
	}
	f.recordedQueries = nil
	// クライアントが長さなどを付けても使わない
	if code, body := e.do(admin, "GET", "/api/kagami/recorded/5/cm?videoFileId=12&duration=1&lateStart=false", ""); code != 200 || !strings.Contains(body, `"ranges":[[1,2]]`) {
		t.Fatalf("途中から録れた録画の CM の区間を返す: %d %s", code, body)
	}
	if want := []string{"12?channelId=3269104120", "12?channelId=3269104120&duration=600&lateStart=true"}; !slices.Equal(f.recordedQueries, want) {
		t.Fatalf("途中から録れた録画で transcoder に渡すクエリ: %v", f.recordedQueries)
	}
	// まだ検出していなければ state だけ返し、録画の長さは調べない。
	// transcoder に聞き直さない（聞き直す間に検出が終わると、区間のない ready を返してしまう）
	f.durationAsked, f.recordedQueries = nil, nil
	if code, body := e.do(admin, "GET", "/api/kagami/recorded/5/cm?videoFileId=13", ""); code != 200 || !strings.Contains(body, `"state":"pending"`) || len(f.durationAsked) != 0 || len(f.recordedQueries) != 1 {
		t.Fatalf("まだ検出していない: %d %s（長さを調べた: %v、transcoder に聞いた: %v）", code, body, f.durationAsked, f.recordedQueries)
	}
	if code, _ := e.do(admin, "GET", "/api/kagami/recorded/5/cm?videoFileId=10", ""); code != 400 {
		t.Fatalf("ほかの録画のファイルは断る: %d", code)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/live/3/cm?quality=720p&audio=main&from=1&to=2&x=y", ""); code != 200 || !strings.Contains(body, `"pending":true`) {
		t.Fatalf("ライブの CM の区間を返す: %d %s", code, body)
	}
	// CM の設定は server が足す（クライアントの x=y や設定は渡さない）
	if f.liveQuery != "audio=main&from=1&minPrograms=3&quality=720p&to=2&useUnjudged=false" {
		t.Fatalf("transcoder に渡すクエリ: %s", f.liveQuery)
	}

	// SSE は届いた分をすぐ送る（次が来るまで溜めない）
	res, err := admin.Get(e.srv.URL + "/api/kagami/live/3/cm/events?quality=720p&audio=main&span=60000&x=y")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewReader(res.Body)
	if line, err := lines.ReadString('\n'); err != nil || line != "data: {\"ranges\":[],\"pending\":false}\n" || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("SSE の最初: %q %v %s", line, err, res.Header.Get("Content-Type"))
	}
	close(f.release)
	if f.eventsQuery != "audio=main&minPrograms=3&quality=720p&span=60000&useUnjudged=false" {
		t.Fatalf("SSE で transcoder に渡すクエリ: %s", f.eventsQuery)
	}
	if code, _ := e.do(admin, "GET", "/api/kagami/live/3259310248/cm/events?quality=720p&audio=main&span=60000", ""); code != 404 {
		t.Fatalf("NHK の SSE は断る: %d", code)
	}

	// NHK は CM が流れないので、解析させない
	if code, _ := e.do(admin, "GET", "/api/kagami/recorded/6/cm?videoFileId=11", ""); code != 404 {
		t.Fatalf("NHK の録画は断る: %d", code)
	}
	if code, _ := e.do(admin, "GET", "/api/kagami/live/3259310248/cm?quality=720p&audio=main&from=1&to=2", ""); code != 404 {
		t.Fatalf("NHK のライブは断る: %d", code)
	}
	if len(f.analyzed) != 0 {
		t.Fatalf("NHK を transcoder に渡した: %v", f.analyzed)
	}
}
