package server

import (
	"testing"
	"time"
)

func jkProgram(title, start, end string) *jikkyoProgram {
	return &jikkyoProgram{Title: title, StartAt: "2026-12-04T" + start + ":00+09:00", EndAt: "2026-12-04T" + end + ":00+09:00"}
}

func at(hhmm string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-04 "+hhmm, jst)
	return t
}

// 2026/12/4 朝の実データから（match.test.ts と同じ）
var testJikkyoChannels = []jikkyoChannel{
	{ID: "jk1", Name: "NHK総合", Present: jkProgram("あさイチ プレミアムトーク 仲野太賀", "08:15", "09:55"), Following: jkProgram("みんなの体操", "09:55", "10:00")},
	{ID: "jk4", Name: "日本テレビ", Present: jkProgram("DayDay.【年末増加！自転車危険運転…飲酒で免許停止▽絶品ご当地うどん】", "09:00", "10:25")},
	{ID: "jk7", Name: "テレビ東京", Present: jkProgram("なないろ日和！プラス", "09:11", "09:21"), Following: jkProgram("Mナビ", "09:21", "09:30")},
	{ID: "jk8", Name: "フジテレビ", Present: jkProgram("ノンストップ！▼12月火災が最多モバ充原因も増加▼イ・ジョンソクデパ地下巡り", "09:00", "11:30")},
	{ID: "jk101", Name: "NHK BS", Present: jkProgram("[再]ダークサイドミステリー", "09:00", "10:00")},
}

func TestFindJikkyoChannel(t *testing.T) {
	cases := []struct {
		name, title, start, kind, want string
	}{
		{"同時に放送しているネット番組", "あさイチ　プレミアムトーク　仲野太賀[字]", "08:15", "GR", "jk1"},
		{"局ごとに副題が違う", "ＤａｙＤａｙ．【福士蒼汰＆志田彩良▽レインボー北海道道の駅▽週末天気】[字]", "09:00", "GR", "jk4"},
		{"地方で終わりが早い", "ノンストップ！▼１２月火災が最多モバ充原因も増加▼イ・ジョンソクデパ地下巡り[字]", "09:00", "GR", "jk8"},
		{"地方独自の番組", "テレショップ  おいしい習慣でスムーズな毎日を！", "09:00", "GR", ""},
		{"遅れネット", "なないろ日和！プラス", "10:30", "GR", ""},
		{"番組情報の切り替えが遅れている", "Mナビ", "09:21", "GR", "jk7"},
		{"BS は地上波と混ぜない", "あさイチ プレミアムトーク 仲野太賀", "08:15", "BS", ""},
		{"BS どうし", "[再]ダークサイドミステリー", "09:00", "BS", "jk101"},
	}
	for _, c := range cases {
		got, ok := findJikkyoChannel(watchingProgram{Name: c.title, StartAt: at(c.start), ChannelType: c.kind}, testJikkyoChannels)
		if (c.want == "" && ok) || (c.want != "" && got.ID != c.want) {
			t.Errorf("%s: %q → %q（期待 %q）", c.name, c.title, got.ID, c.want)
		}
	}
}

func TestParseJikkyoTime(t *testing.T) {
	a, ok1 := parseJikkyoTime("2026-12-05T04:00:00")
	b, ok2 := parseJikkyoTime("2026-12-05T04:00:00+09:00")
	if !ok1 || !ok2 || !a.Equal(b) {
		t.Fatalf("時差のない時刻は日本時間として読む: %v %v", a, b)
	}
}
