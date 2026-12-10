package main

// 音の出力先。Raspberry Pi OS Lite には PulseAudio も PipeWire もないので、Chromium は ALSA の default
// （Pi ではイヤホン端子）に音を出す。TV がつながっている HDMI の口の ALSA デバイスを Chromium に渡す

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var hdmiConnector = regexp.MustCompile(`-HDMI-A-(\d+)$`)

// hdmiAudioDevice はつながっている HDMI の口の ALSA デバイス。root は / （テストでは一時ディレクトリ）。
// Pi の HDMI-A-1 / HDMI-A-2 の音は、ALSA のカード vc4hdmi0 / vc4hdmi1 になる。見つからなければ空
func hdmiAudioDevice(root string) string {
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
		// hdmi: は IEC958 に包んで出す（vc4 の HDMI は生の PCM を受け付けない）
		return "hdmi:CARD=" + card + ",DEV=0"
	}
	return ""
}
