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
	d := encoding.Defaults().Archive
	got := strings.Join(mainArgs("/w", d, "/dev/dri/renderD128"), " ")
	if !strings.Contains(got, "-vf yadif -c:v libx264 -preset medium -crf 23 -profile:v high -pix_fmt yuv420p -c:a aac -ac 2 -ar 48000 -b:a 192k") || strings.Contains(got, "vaapi") {
		t.Fatalf("既定の引数: %s", got)
	}
	if sub := strings.Join(subArgs("/w", d), " "); !strings.Contains(sub, "-b:a 128k") {
		t.Fatalf("副音声の既定: %s", sub)
	}
	s := encoding.Archive{Encoder: encoding.Software, Profile: "main", Deinterlace: "none", Preset: "slow", CRF: 20, QP: 23, AudioBitrate: 256, SubAudioBitrate: 96}
	got = strings.Join(mainArgs("/w", s, ""), " ")
	if strings.Contains(got, "-vf") || !strings.Contains(got, "-preset slow -crf 20 -profile:v main") || !strings.Contains(got, "-b:a 256k") {
		t.Fatalf("設定の引数: %s", got)
	}
	if sub := strings.Join(subArgs("/w", s), " "); !strings.Contains(sub, "-b:a 96k") {
		t.Fatalf("副音声: %s", sub)
	}
	// GPU はデコードと解除を CPU で行い、固定 QP でエンコードする
	s.Encoder, s.Deinterlace, s.QP = encoding.VAAPI, "bwdif", 25
	got = strings.Join(mainArgs("/w", s, "/dev/dri/renderD128"), " ")
	for _, want := range []string{
		"-init_hw_device vaapi=va:/dev/dri/renderD128 -filter_hw_device va -fflags",
		"-vf bwdif,format=nv12,hwupload -c:v h264_vaapi -profile:v main -rc_mode CQP -qp 25 -c:a aac",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q がない: %s", want, got)
		}
	}
	if strings.Contains(got, "-crf") || strings.Contains(got, "-preset") {
		t.Fatalf("GPU では CRF とプリセットを使わない: %s", got)
	}
}
