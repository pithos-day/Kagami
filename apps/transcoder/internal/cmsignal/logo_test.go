package cmsignal

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"testing/fstest"
)

// logoFrames は、右上にロゴ（四角の枠）があるコマと、ないコマ（CM）を作る。背景は毎コマ変わるノイズ。
// wipe が true のコマには、左上にワイプ（ロゴより大きくはっきりした枠）も出す
func logoFrames(withLogo []bool, wipe ...[]bool) []corners {
	rng := rand.New(rand.NewPCG(1, 2))
	frames := make([]corners, len(withLogo))
	for i, logo := range withLogo {
		frame := make([]byte, logoFrameWidth*logoFrameHeight)
		for p := range frame {
			frame[p] = uint8(80 + rng.IntN(60))
		}
		if len(wipe) > 0 && wipe[0][i] {
			for y := 10; y < 80; y++ {
				for x := 20; x < 140; x++ {
					if y < 14 || y >= 76 || x < 24 || x >= 136 {
						frame[y*logoFrameWidth+x] = 255
					}
				}
			}
		}
		if logo {
			for y := 20; y < 50; y++ {
				for x := 560; x < 620; x++ {
					if y < 23 || y >= 47 || x < 563 || x >= 617 {
						frame[y*logoFrameWidth+x] = 240
					}
				}
			}
		}
		frames[i] = cutCorners(frame)
	}
	return frames
}

func TestLogoScores(t *testing.T) {
	withLogo := make([]bool, 300)
	for i := range withLogo {
		// 60〜120 秒と 200〜230 秒が CM
		withLogo[i] = !(i >= 60 && i < 120) && !(i >= 200 && i < 230)
	}
	scores := LogoScores(logoFrames(withLogo))
	if len(scores) != len(withLogo) {
		t.Fatalf("len = %d, want %d", len(scores), len(withLogo))
	}
	for i, s := range scores {
		if withLogo[i] && s < 0.5 {
			t.Errorf("%d 秒はロゴがあるのに %.2f", i, s)
		}
		if !withLogo[i] && s > 0.2 {
			t.Errorf("%d 秒はロゴがないのに %.2f", i, s)
		}
	}
}

func TestLogoScoresPrefersLongerPresence(t *testing.T) {
	// 右上のロゴは CM（60〜120 秒）のほかはずっと出ていて、左上のワイプは 150〜250 秒にだけ出る
	withLogo := make([]bool, 300)
	wipe := make([]bool, 300)
	for i := range withLogo {
		withLogo[i] = i < 60 || i >= 120
		wipe[i] = i >= 150 && i < 250
	}
	scores := LogoScores(logoFrames(withLogo, wipe))
	if scores == nil || scores[30] < 0.5 || scores[90] > 0.2 || scores[200] < 0.5 {
		t.Errorf("ワイプではなくロゴの隅を使うはず: 30 秒 %.2f, 90 秒 %.2f, 200 秒 %.2f", scores[30], scores[90], scores[200])
	}
}

func TestLogoScoresWithoutLogo(t *testing.T) {
	if got := LogoScores(logoFrames(make([]bool, 120))); got != nil {
		t.Errorf("ロゴがないのに %d 個の値を返した", len(got))
	}
	if got := LogoScores(nil); got != nil {
		t.Error("コマがないのに値を返した")
	}
}

func TestAnalyzerLogo(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg がありません")
	}
	// 右上に白い枠（ロゴ）が出ている 20 秒の映像。8〜14 秒は枠を消す（CM）
	ts := filepath.Join(t.TempDir(), "in.ts")
	out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "testsrc2=s=1280x720:r=30:d=20",
		"-f", "lavfi", "-i", "sine=f=440:d=20",
		"-vf", "drawbox=x=1130:y=40:w=110:h=60:color=white:t=6:enable='not(between(t,8,14))'",
		"-c:v", "mpeg2video", "-g", "15", "-c:a", "mp2", ts).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
	s, err := Analyzer{FFmpeg: ffmpeg}.Run(context.Background(), []string{"-i", ts}, Options{KeyframesOnly: true, Logo: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Logo) < 19 || len(s.Logo) > 21 {
		t.Fatalf("1 秒ごとに 20 個ほどのはずが %d 個: %v", len(s.Logo), s.Logo)
	}
	// testsrc2 の隅には動かない模様もあるので、枠が消えても 0 にはならない
	for i, v := range s.Logo {
		cm := i >= 9 && i <= 13
		if cm && v > 0.6 || !cm && (i < 7 || i > 15) && v < 0.9 {
			t.Errorf("%d 秒: %.2f（%v）", i, v, s.Logo)
		}
	}
}

// repoWatermarks はリポジトリの手で作った型（apps/transcoder/watermarks）
func repoWatermarks(t *testing.T) map[int64]*WatermarkTemplate {
	t.Helper()
	m, err := LoadWatermarks(os.DirFS("../../watermarks"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestLoadWatermarks(t *testing.T) {
	// 札幌テレビ（network_id 32691）は手で作った型がある。NHK は CM がないので型がない
	s, err := NewWatermarkStore("", repoWatermarks(t), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if w := s.Template(3269104120); w == nil || w.Name != "STV" || len(w.Points) == 0 {
		t.Errorf("STV の型がありません: %+v", w)
	}
	if w := s.Template(3259210240); w != nil {
		t.Errorf("型のない局で %s の型を返した", w.Name)
	}
	if w := s.Template(0); w != nil {
		t.Error("チャンネルがわからないのに型を返した")
	}
	bad := map[string]string{
		"name.json": `{"name":"x","points":[[10,10,1,1]]}`,
		"1.json":    `{"name":"x","points":[]}`,
		"2.json":    `{"name":"x","points":[[0,10,1,1]]}`,
		"3.json":    `{`,
	}
	for name, body := range bad {
		if _, err := LoadWatermarks(fstest.MapFS{name: {Data: []byte(body)}}); err == nil {
			t.Errorf("%s %s を読めてしまう", name, body)
		}
	}
}

func TestWatermarkScores(t *testing.T) {
	// 右上の隅に四角の枠を描いたコマから型を作り、枠のあるコマとないコマを比べる
	withLogo := logoFrames([]bool{true, false, true})
	tmpl := &WatermarkTemplate{Name: "test"}
	img := withLogo[0][1]
	for y := 2; y < LogoCornerH-2; y++ {
		for x := 2; x < LogoCornerW-2; x++ {
			p := y*LogoCornerW + x
			if fx, fy := gx(img, p), gy(img, p); fx*fx+fy*fy > 80*80 {
				tmpl.Points = append(tmpl.Points, [4]float32{float32(x), float32(y), fx, fy})
			}
		}
	}
	scores := WatermarkScores(withLogo, tmpl)
	// 背景は毎コマ変わるノイズなので、枠がなくても向きがたまたま合う画素が 4 分の 1 ほどある
	if scores[0] < 0.9 || scores[2] < 0.9 || scores[1] > 0.35 {
		t.Errorf("枠のあるコマは 1 に近く、ないコマは低いはず: %v", scores)
	}
}
