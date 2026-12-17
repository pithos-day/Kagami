package media

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestParseTuners(t *testing.T) {
	body := `[
		{"isFree":false,"users":[
			{"streamSetting":{"networkId":32693,"serviceId":4136}},
			{"streamSetting":{"networkId":32693,"serviceId":4136}}
		]},
		{"isFree":false,"users":[{"streamSetting":{"networkId":32736}}]},
		{"isFree":true,"users":[]}
	]`
	got, err := parseTuners(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 3 || got.Free != 1 {
		t.Fatalf("数と空き: %+v", got)
	}
	// types のないチューナーは、どの放送波も受信できるものとして数える（JSON では null ではなく空の配列）
	if total, free := got.For("BS"); total != 3 || free != 1 || len(got.Groups) != 1 || got.Groups[0].Types == nil {
		t.Fatalf("放送波の分からないチューナー: %+v", got)
	}
	// 同じチャンネルは 1 回だけ、サービスを選ばない受信は数えない
	if !slices.Equal(got.Channels, []int64{3269304136}) {
		t.Fatalf("受信しているチャンネル: %v", got.Channels)
	}
}

func TestParseServiceUsage(t *testing.T) {
	body := `[{"name":"GV-M2TV","users":[
		{"url":"/api/services/1/stream?decode=1","streamInfo":{"0":{"packet":5,"drop":9}}},
		{"url":"/api/services/1/stream?decode=0","streamInfo":{"0":{"packet":5,"drop":1},"273":{"packet":100,"drop":3}}}
	]}]`
	if u, ok := parseServiceUsage(strings.NewReader(body), "/api/services/1/stream?decode=0"); !ok || u.Drops != 4 || u.Tuner != "GV-M2TV" {
		t.Fatalf("測っているストリームの drop の合計は 4、チューナーは GV-M2TV: %+v %v", u, ok)
	}
	if _, ok := parseServiceUsage(strings.NewReader(body), "/api/services/2/stream?decode=0"); ok {
		t.Fatal("ないストリーム")
	}
}

// 地上波 2 本（1 本が空き）と、BS・CS を両方受信できる 2 本（どちらも使用中）
const mixedTuners = `[
	{"types":["GR"],"isFree":true,"users":[]},
	{"types":["GR"],"isFree":false,"users":[]},
	{"types":["BS","CS"],"isFree":false,"users":[]},
	{"types":["CS","BS"],"isFree":false,"users":[]}
]`

func TestParseTunersGroupsByType(t *testing.T) {
	got, err := parseTuners(strings.NewReader(mixedTuners))
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 4 || got.Free != 1 || len(got.Groups) != 2 {
		t.Fatalf("全体と組: %+v", got)
	}
	for typ, want := range map[string][2]int{"GR": {2, 1}, "BS": {2, 0}, "CS": {2, 0}, "SKY": {0, 0}, "": {4, 1}} {
		if total, free := got.For(typ); total != want[0] || free != want[1] {
			t.Errorf("%q: 数 %d・空き %d（期待は %v）", typ, total, free, want)
		}
	}
}

// 地上波のチューナーが空いていても、BS のチャンネルには空きがない
func TestTunersBusyCountsOnlyTunersOfTheChannelType(t *testing.T) {
	mirakurun := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tuners":
			io.WriteString(w, mixedTuners)
		case "/api/services/400101":
			io.WriteString(w, `{"channel":{"type":"BS","channel":"BS15_0"}}`)
		case "/api/services/3273601024":
			io.WriteString(w, `{"channel":{"type":"GR","channel":"27"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(mirakurun.Close)
	rt := Runtime{MirakurunURL: mirakurun.URL}
	logger := slog.New(slog.DiscardHandler)
	if !rt.TunersBusy(logger, 400101) {
		t.Error("BS のチューナーは空いていない")
	}
	if rt.TunersBusy(logger, 3273601024) {
		t.Error("地上波のチューナーは空いている")
	}
	// 放送波が分からないチャンネルは、全部のチューナーで数える
	if rt.TunersBusy(logger, 999) {
		t.Error("分からないチャンネルは全体の空きで決める")
	}
	bs, err := rt.TunersFor(context.Background(), 400101)
	if err != nil || bs.Type != "BS" || bs.Total != 2 || bs.Free != 0 {
		t.Errorf("BS の数と空き: %+v %v", bs, err)
	}
}
