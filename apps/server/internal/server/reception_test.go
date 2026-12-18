package server

import (
	"testing"
	"time"
)

func TestReceptionMarks(t *testing.T) {
	cn := func(v float64) *float64 { return &v }
	good := receptionSample{ChannelID: 1, OK: true, Tuner: "T2", CN: cn(21), Packets: 10000}
	weak := receptionSample{ChannelID: 1, OK: true, Tuner: "T2", CN: cn(18), Packets: 10000}
	bad := receptionSample{ChannelID: 1, OK: true, Tuner: "T1", CN: cn(15.2), Packets: 10000}
	failed := receptionSample{ChannelID: 1, Tuner: "T1", CN: cn(15.2)}
	// パケットの欠けは短い測定では当たり外れが大きいので、印には使わない。C/N を読めない環境では、受信できれば良いとみなす
	noisy := receptionSample{ChannelID: 1, OK: true, Tuner: "T3", Packets: 10000, Errors: 300}

	cases := []struct {
		name    string
		samples []receptionSample
		level   string
		reason  string
		tuner   string
	}{
		{"1 回だけでは出さない", []receptionSample{bad}, "", "", ""},
		{"悪いのが続かなければ出さない", []receptionSample{bad, good, bad}, "", "", ""},
		{"続けて C/N が低い", []receptionSample{good, weak, weak}, "weak", "cn", "T2"},
		{"続けて C/N がかなり低い", []receptionSample{weak, bad}, "bad", "cn", "T1"},
		{"続けて受信できない", []receptionSample{failed, failed}, "bad", "failed", "T1"},
		{"弱いあとに受信できない", []receptionSample{weak, failed}, "bad", "failed", "T1"},
		{"欠けだけでは出さない", []receptionSample{noisy, noisy}, "", "", ""},
		// 境目の近くで出たり消えたりしないよう、1 回良くなっただけでは消さない（中身は最後に悪かったときのもの）
		{"1 回良くなっても消さない", []receptionSample{weak, bad, good}, "bad", "cn", "T1"},
		{"続けて良くなったら消す", []receptionSample{weak, weak, good, good}, "", "", ""},
		{"消えたあとの 1 回では出さない", []receptionSample{weak, weak, good, good, weak}, "", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := NewLiveThumbnails()
			for _, s := range c.samples {
				l.record(s)
			}
			got := l.warnings(time.UnixMilli(0))
			if c.level == "" {
				if len(got) != 0 {
					t.Fatalf("出さないはず: %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Level != c.level || got[0].Reason != c.reason || got[0].Tuner != c.tuner {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestLiveThumbnailsKeepsRecentSamples(t *testing.T) {
	l := NewLiveThumbnails()
	for i := range receptionKeep + 2 {
		l.record(receptionSample{ChannelID: 1, At: int64(i), OK: true, Tuner: "T1"})
	}
	if got := l.recent[1]; len(got) != receptionKeep || got[0].At != 2 {
		t.Fatalf("直近だけ残す: %+v", got)
	}
	// チューナーが割り当てられる前に失敗したものは、受信の良し悪しではないので覚えない
	l.record(receptionSample{ChannelID: 2, At: 1})
	l.record(receptionSample{ChannelID: 2, At: 2})
	if len(l.byTuner) != 1 || len(l.recent[2]) != 0 || len(l.warnings(time.UnixMilli(0))) != 0 {
		t.Fatalf("チューナーが分からない失敗: %+v %+v", l.byTuner, l.recent)
	}
	// 放送が終わったチャンネルの受信状況は捨てる
	l.forgetReception(func(id int64) bool { return id != 1 })
	if len(l.recent) != 0 || len(l.byTuner) != 0 {
		t.Fatalf("放送が終わったあと: %+v %+v", l.recent, l.byTuner)
	}
}
