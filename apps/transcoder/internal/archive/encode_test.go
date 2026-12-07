package archive

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tailbuf"
)

func TestKillAndWaitStopsStartedCommands(t *testing.T) {
	// ffmpeg と同じく、入力を待ち続けるコマンド（stdin はパイプ、stderr はファイルでない書き先）
	cmd := exec.Command("cat")
	if _, err := cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = tailbuf.New(64)
	if err := cmd.Start(); err != nil {
		t.Skip("cat を起動できません:", err)
	}
	done := make(chan struct{})
	go func() {
		killAndWait([]*exec.Cmd{cmd})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("止まりません")
	}
	if cmd.ProcessState == nil {
		t.Fatal("Wait していません")
	}
}

func TestMainArgsFollowEncodingSettings(t *testing.T) {
	// 既定の設定は、設定を入れる前に固定していた値と同じ
	got := strings.Join(mainArgs("/w", encoding.Defaults()), " ")
	if !strings.Contains(got, "-vf yadif -c:v libx264 -preset medium -crf 23 -profile:v high -pix_fmt yuv420p -c:a aac -ac 2 -ar 48000 -b:a 192k") {
		t.Fatalf("既定の引数: %s", got)
	}
	if sub := strings.Join(subArgs("/w", encoding.Defaults()), " "); !strings.Contains(sub, "-b:a 128k") {
		t.Fatalf("副音声の既定: %s", sub)
	}
	s := encoding.Defaults()
	s.Deinterlace, s.Profile = "none", "main"
	s.Archive = encoding.Archive{Preset: "slow", CRF: 20, AudioBitrate: 256, SubAudioBitrate: 96}
	got = strings.Join(mainArgs("/w", s), " ")
	if strings.Contains(got, "-vf") || !strings.Contains(got, "-preset slow -crf 20 -profile:v main") || !strings.Contains(got, "-b:a 256k") {
		t.Fatalf("設定の引数: %s", got)
	}
	if sub := strings.Join(subArgs("/w", s), " "); !strings.Contains(sub, "-b:a 96k") {
		t.Fatalf("副音声: %s", sub)
	}
}
