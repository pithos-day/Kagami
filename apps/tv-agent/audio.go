package main

// 音の出力先。TV がつながっている HDMI の口から出す。
//
// PipeWire（pipewire-pulse）があれば、その口のシンクを既定にする。Chromium は PulseAudio に音を出し、
// 映像の音とデータ放送の効果音（AudioContext）を PipeWire が混ぜる。
// PipeWire がなければ、その口の ALSA デバイスを Chromium に渡す。Pi の HDMI の ALSA デバイスは
// 同時に 1 つしか開けないので、このときは映像の音のほかは鳴らない（効果音は Device or resource busy になる）

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var hdmiConnector = regexp.MustCompile(`-HDMI-A-(\d+)$`)

// pulseWait は PipeWire が起動して、HDMI のシンクが出てくるまで待つ時間
const pulseWait = 15 * time.Second

// hdmiCard はつながっている HDMI の口の ALSA のカード（vc4hdmi1 など）。root は /（テストでは一時ディレクトリ）。
// Pi の HDMI-A-1 / HDMI-A-2 の音は、ALSA のカード vc4hdmi0 / vc4hdmi1 になる。見つからなければ空
func hdmiCard(root string) string {
	dirs, _ := filepath.Glob(filepath.Join(root, "sys/class/drm/card*-HDMI-A-*"))
	sort.Strings(dirs)
	for _, dir := range dirs {
		m := hdmiConnector.FindStringSubmatch(dir)
		if m == nil {
			continue
		}
		status, err := os.ReadFile(filepath.Join(dir, "status"))
		if err != nil || strings.TrimSpace(string(status)) != "connected" {
			continue
		}
		var n int
		fmt.Sscan(m[1], &n)
		card := fmt.Sprintf("vc4hdmi%d", n-1)
		if _, err := os.Stat(filepath.Join(root, "proc/asound", card)); err != nil {
			continue
		}
		return card
	}
	return ""
}

// alsaDevice は ALSA のカードの HDMI の出力。hdmi: は IEC958 に包んで出す（vc4 の HDMI は生の PCM を受け付けない）
func alsaDevice(card string) string { return "hdmi:CARD=" + card + ",DEV=0" }

// pulseCardName は ALSA のカード（vc4hdmi1）の、PipeWire での名前（alsa.card_name の vc4-hdmi-1）
func pulseCardName(card string) string {
	if n, ok := strings.CutPrefix(card, "vc4hdmi"); ok {
		return "vc4-hdmi-" + n
	}
	return card
}

type pulseSink struct {
	Name       string            `json:"name"`
	Properties map[string]string `json:"properties"`
}

// findPulseSink は pactl -f json list sinks の出力から、ALSA のカードのシンクの名前を探す
func findPulseSink(out []byte, card string) string {
	var sinks []pulseSink
	if err := json.Unmarshal(out, &sinks); err != nil {
		return ""
	}
	name := pulseCardName(card)
	for _, s := range sinks {
		if s.Properties["alsa.card_name"] == name || s.Properties["alsa.id"] == card {
			return s.Name
		}
	}
	return ""
}

func pactl(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "pactl", args...).Output()
}

// audioPlan は音の出し方。args は Chromium に足す引数で、残りは画面が出たあとにすること
type audioPlan struct {
	args []string
	// retryCard は、PipeWire で HDMI の出力が見つからず、画面が出たあとに探し直す ALSA のカード（なければ空。retryPulseSink）
	retryCard string
	// waitTV は、TV が消えていて音を出す HDMI の口がまだ決まっていないので、つくのを待って決めるか（waitTVAudio）
	waitTV bool
}

// planAudio は音の出力先を決める
func (a *agent) planAudio(ctx context.Context) audioPlan {
	if a.cfg.AudioDevice != "" {
		a.log.Info("音を出す先", "device", a.cfg.AudioDevice)
		return audioPlan{args: []string{"--alsa-output-device=" + a.cfg.AudioDevice}}
	}
	_, err := exec.LookPath("pactl")
	hasPactl := err == nil
	card := hdmiCard("/")
	if card == "" {
		return audioPlan{waitTV: hasPactl && noDisplay("/")}
	}
	var plan audioPlan
	if hasPactl {
		if sink, ok := a.usePulseSink(ctx, card); ok {
			a.log.Info("音を出す先", "sink", sink)
			return plan
		}
		plan.retryCard = card
		a.log.Warn("PipeWire で HDMI の出力が見つかりません。ALSA に直接出します（効果音は鳴りません）", "card", card)
	}
	device := alsaDevice(card)
	a.log.Info("音を出す先", "device", device)
	plan.args = []string{"--alsa-output-device=" + device}
	return plan
}

// usePulseSink は PipeWire（pactl）で card の HDMI のシンクを既定の出力にし、音量を 100% にする。
// pulseWait のあいだ見つからなければ false
func (a *agent) usePulseSink(ctx context.Context, card string) (string, bool) {
	// PipeWire はソケットで起動するので、最初の問い合わせで動き出す。HDMI のシンクは少しあとに出てくる
	deadline := time.Now().Add(pulseWait)
	for {
		if sink, ok := a.trySetPulseSink(ctx, card); ok {
			return sink, true
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return "", false
		}
		time.Sleep(time.Second)
	}
}

// trySetPulseSink は card の HDMI のシンクを一度だけ探し、あれば既定の出力にする
func (a *agent) trySetPulseSink(ctx context.Context, card string) (string, bool) {
	out, err := pactl(ctx, "-f", "json", "list", "sinks")
	if err != nil {
		return "", false
	}
	sink := findPulseSink(out, card)
	if sink == "" {
		return "", false
	}
	if _, err := pactl(ctx, "set-default-sink", sink); err != nil {
		return "", false
	}
	// WirePlumber は新しい出力の音量を 40% にする。音量は視聴用ページ（リモコン）で決めるので、出力は 100% にする
	if _, err := pactl(ctx, "set-sink-volume", sink, "100%"); err != nil {
		a.log.Warn("HDMI の出力の音量を変えられません", "err", err)
	}
	_, _ = pactl(ctx, "set-sink-mute", sink, "0")
	return sink, true
}

// waitTVAudio は、TV が消えているときに起動したあと、TV がつくのを待って音の出力先を決める。
// 決めなければ、既定の出力（イヤホン端子）に音が出る
func (a *agent) waitTVAudio(ctx context.Context) {
	for {
		if card := hdmiCard("/"); card != "" {
			a.retryPulseSink(ctx, card)
			return
		}
		if sleepCtx(ctx, time.Second) != nil {
			return
		}
	}
}

// retryPulseSink は、Chromium を起動する前に PipeWire で HDMI の出力が見つからなかったとき、画面が出たあとに探し直す。
//
// WirePlumber は起動したときに一度だけ HDMI のデバイスを開けるか試し、開けなければ出力を作らない。
// vc4 の HDMI は画面を出す（cage がモードを設定する）まで開けないので、端末の起動では WirePlumber が先になり、
// HDMI の出力がないままになる。PipeWire が動いていると Chromium は --alsa-output-device を見ずに
// 既定の出力（イヤホン端子）に音を出すので、TV から音が出ない。
// WirePlumber を起動し直して出力を作らせ、既定にする（Chromium の音は既定の出力に付いてくる）
func (a *agent) retryPulseSink(ctx context.Context, card string) {
	if sink, ok := a.trySetPulseSink(ctx, card); ok {
		a.log.Info("音を出す先", "sink", sink)
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	out, err := exec.CommandContext(rctx, "systemctl", "--user", "restart", "wireplumber.service").CombinedOutput()
	cancel()
	if err != nil {
		a.log.Warn("WirePlumber を起動し直せません", "err", err, "output", strings.TrimSpace(string(out)))
		return
	}
	if sink, ok := a.usePulseSink(ctx, card); ok {
		a.log.Info("WirePlumber を起動し直して、音を出す先を HDMI にしました", "sink", sink)
		return
	}
	a.log.Warn("WirePlumber を起動し直しても、HDMI の出力が見つかりません", "card", card)
}
