package archive

import (
	"slices"
	"strings"
	"testing"
)

func TestParseVideoProbe(t *testing.T) {
	w, h, sar, err := parseVideoProbe([]byte(`{"streams":[{"width":1440,"height":1080,"sample_aspect_ratio":"4:3"}]}`))
	if err != nil || w != 1440 || h != 1080 || sar != "4/3" {
		t.Fatalf("1440x1080 4/3 のはず: %d %d %q %v", w, h, sar, err)
	}
	if _, _, sar, _ := parseVideoProbe([]byte(`{"streams":[{"width":1920,"height":1080,"sample_aspect_ratio":"0:1"}]}`)); sar != "1" {
		t.Fatalf("分からなければ正方形の画素: %q", sar)
	}
	if _, _, _, err := parseVideoProbe([]byte(`{"streams":[]}`)); err == nil {
		t.Fatal("映像がなければエラー")
	}
}

func TestArgsWithPrefix(t *testing.T) {
	pre := prefix{path: "/work/prefix.ts", duration: 600, width: 1440, height: 1080, sar: "4/3"}
	args := mainArgs("/work", pre)
	joined := strings.Join(args, " ")
	// 足す TS が入力 0、録画が入力 1 で、足す分を録画の大きさに合わせてからつなげる
	if !strings.Contains(joined, "-f mpegts -t 600.000 -i /work/prefix.ts") ||
		strings.Index(joined, "/work/prefix.ts") > strings.Index(joined, "pipe:0") {
		t.Fatalf("足す TS を先に読む: %s", joined)
	}
	if !strings.Contains(joined, "[0:v:0]scale=1440:1080,setsar=4/3[pv];[1:v:0]yadif[mv]") ||
		!strings.Contains(joined, "concat=n=2:v=1:a=1[v][a]") {
		t.Fatalf("つなげるフィルター: %s", joined)
	}
	if !slices.Contains(args, "1:d") || slices.Contains(args, "0:d") {
		t.Fatalf("字幕は録画（入力 1）から取る: %s", joined)
	}

	sub := strings.Join(subArgs("/work", pre), " ")
	if !strings.Contains(sub, "[1:a:1]") || !strings.Contains(sub, "-map [a]") {
		t.Fatalf("副音声の前にも足す: %s", sub)
	}

	// 足さないときはいままでどおり
	plain := strings.Join(mainArgs("/work", prefix{}), " ")
	if strings.Contains(plain, "filter_complex") || !strings.Contains(plain, "-map 0:v:0 -map 0:a:0 -vf yadif") {
		t.Fatalf("足さないときの引数: %s", plain)
	}
}
