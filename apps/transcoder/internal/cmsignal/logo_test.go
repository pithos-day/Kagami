package cmsignal

import (
	"context"
	"math/rand/v2"
	"os/exec"
	"path/filepath"
	"testing"
)

// logoFrames は、右上にロゴ（四角の枠）があるコマと、ないコマ（CM）を作る。背景は毎コマ変わるノイズ
func logoFrames(withLogo []bool) []corners {
	rng := rand.New(rand.NewPCG(1, 2))
	frames := make([]corners, len(withLogo))
	for i, logo := range withLogo {
		frame := make([]byte, logoFrameWidth*logoFrameHeight)
		for p := range frame {
			frame[p] = uint8(80 + rng.IntN(60))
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
