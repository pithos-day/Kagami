package media

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseTunersTreatsSnapshotsAsFree(t *testing.T) {
	body := `[
		{"types":["GR"],"isFree":false,"isAvailable":true,"users":[
			{"agent":"kagami-snapshot","streamSetting":{"channel":{"type":"GR","channel":"13"},"networkId":32593,"serviceId":10248}}
		]},
		{"types":["GR"],"isFree":false,"isAvailable":true,"users":[]},
		{"types":["GR"],"isFree":false,"isAvailable":false,"users":[]},
		{"types":["GR"],"isFree":false,"isAvailable":true,"users":[
			{"agent":"Mirakurun","streamSetting":{"channel":{"type":"GR","channel":"19"},"networkId":32690}}
		]}
	]`
	got, err := parseTuners(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	// サムネイルを取るだけのチューナーと、使う人がいなくなって選局したままのチューナーは空き。止めている途中のものは空きではない
	if got.Total != 4 || got.Free != 2 {
		t.Fatalf("数と空き: %+v", got)
	}
	// サムネイルを取っているチャンネルは、受信しているチャンネルに入れない（視聴中に見えてしまう）
	if len(got.Channels) != 0 {
		t.Fatalf("受信しているチャンネル: %v", got.Channels)
	}
	if got.receiving(physicalChannel{"GR", "13"}) || !got.receiving(physicalChannel{"GR", "19"}) {
		t.Fatalf("選局している物理チャンネル: %+v", got.tuned)
	}
}

// mirakurunStub は /api/services/{id}（どれも GR の 19）と /api/tuners（tuners）を返す
func mirakurunStub(t *testing.T, tuners string) Runtime {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/services/{id}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"channel":{"type":"GR","channel":"19"}}`))
	})
	mux.HandleFunc("GET /api/tuners", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(tuners))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return Runtime{MirakurunURL: srv.URL}
}

func TestCanSnapshot(t *testing.T) {
	const epgOn = `{"agent":"","streamSetting":{"channel":{"type":"GR","channel":"%s"},"networkId":1}}`
	const free = `{"types":["GR"],"isFree":true,"isAvailable":true,"users":[]}`
	cases := []struct {
		name   string
		tuners string
		spare  int
		want   bool
	}{
		{"空きがある", `[` + free + `]`, 0, true},
		// 最後の 1 本を使うと、その間に始まった録画が視聴を止めることがある
		{"空きが 1 本で、1 本は空けておく", `[` + free + `]`, 1, false},
		{"空きが 2 本で、1 本は空けておく", `[` + free + `,` + free + `]`, 1, true},
		// 空きがないのに選局すると、番組表の取得（優先度 -1）を止めてしまう
		{"番組表の取得だけが使っている", `[{"types":["GR"],"isFree":false,"isAvailable":true,"users":[` + strings.Replace(epgOn, "%s", "21", 1) + `]}]`, 0, false},
		// チューナーを増やさないので、空けておく数には関係なく取る
		{"同じ物理チャンネルを受信している", `[{"types":["GR"],"isFree":false,"isAvailable":true,"users":[` + strings.Replace(epgOn, "%s", "19", 1) + `]}]`, 1, true},
		{"空いているのは BS だけ", `[{"types":["BS"],"isFree":true,"isAvailable":true,"users":[]}]`, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := mirakurunStub(t, c.tuners).canSnapshot(context.Background(), 1, c.spare)
			if err != nil || got != c.want {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}

func TestSnapshotterYieldPauses(t *testing.T) {
	now := time.Unix(1000, 0)
	// チューナーに空きがないので、止めていなくても取らない（Mirakurun のストリームは開かない）
	s := NewSnapshotter(mirakurunStub(t, `[]`))
	s.now = func() time.Time { return now }
	s.Yield()
	if _, err := s.Take(context.Background(), 1, 0); !errors.Is(err, ErrSnapshotBusy) {
		t.Fatalf("譲った直後: %v", err)
	}
	if !s.yielded() {
		t.Fatal("譲った直後は止まっているはず")
	}
	now = now.Add(snapshotPause)
	if s.yielded() {
		t.Fatal("待ち時間が過ぎたら取り直せるはず")
	}
}

func TestSnapshotterYieldCancelsTake(t *testing.T) {
	// 選局を待たせたまま（応答を返さない）にして、譲ったら打ち切られるのを確かめる
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/services/{id}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"channel":{"type":"GR","channel":"19"}}`))
	})
	mux.HandleFunc("GET /api/tuners", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"types":["GR"],"isFree":true,"isAvailable":true,"users":[]}]`))
	})
	opened := make(chan string, 1)
	mux.HandleFunc("GET /api/services/{id}/stream", func(_ http.ResponseWriter, r *http.Request) {
		opened <- r.Header.Get("User-Agent")
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer close(release)

	s := NewSnapshotter(Runtime{MirakurunURL: srv.URL, FFmpeg: "false"})
	done := make(chan error, 1)
	go func() {
		_, err := s.Take(context.Background(), 1, 0)
		done <- err
	}()
	if agent := <-opened; agent != SnapshotAgent {
		t.Fatalf("User-Agent: %q", agent)
	}
	s.Yield()
	select {
	case err := <-done:
		if !errors.Is(err, ErrSnapshotBusy) {
			t.Fatalf("譲ったとき: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("譲っても受信が打ち切られません")
	}
}
