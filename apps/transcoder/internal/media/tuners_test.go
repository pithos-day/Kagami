package media

import (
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
