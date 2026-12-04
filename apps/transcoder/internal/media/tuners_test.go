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
