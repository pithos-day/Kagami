package archive

import (
	"os/exec"
	"testing"
	"time"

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
