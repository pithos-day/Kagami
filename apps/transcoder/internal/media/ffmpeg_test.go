package media

import (
	"slices"
	"strings"
	"testing"
)

func indexOf(args []string, v string) int { return slices.Index(args, v) }

func TestArgsVAAPILive(t *testing.T) {
	q, _ := FindQuality("720p")
	args := Encoder{HWAccel: "vaapi", VAAPIDevice: "/dev/dri/renderD128"}.Args(Source{Kind: Live, ChannelID: 1}, q, "pipe:0")
	joined := strings.Join(args, " ")

	for _, want := range []string{
		"-hwaccel vaapi",
		"-f mpegts -i pipe:0",
		"scale_vaapi=w=1280:h=720",
		"-c:v h264_vaapi",
		"-g 60 -keyint_min 60",
		"-hls_list_size 6",
		"delete_segments",
		"-map 0:d? ",
		"-c:d copy -hls_segment_type mpegts -hls_segment_filename seg%06d.ts",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("引数に %q がない: %s", want, joined)
		}
	}
	if strings.Contains(joined, "-ss") {
		t.Errorf("ライブに -ss は付けない: %s", joined)
	}
	// デコーダーのオプションは入力より前
	if indexOf(args, "-dual_mono_mode") > indexOf(args, "-i") {
		t.Errorf("-dual_mono_mode は -i より前に置く: %s", joined)
	}
	if args[len(args)-1] != PlaylistName {
		t.Errorf("最後は出力のプレイリスト: %s", args[len(args)-1])
	}
}

func TestArgsSoftwareRecorded(t *testing.T) {
	q, _ := FindQuality("480p")
	args := Encoder{HWAccel: "software"}.Args(Source{Kind: Recorded, VideoFileID: 2, Position: 90.5}, q, "http://epg/api/videos/2")
	joined := strings.Join(args, " ")

	for _, want := range []string{"-ss 90.500", "-c:v libx264", "scale=854:480", "-hls_playlist_type event", "-hls_list_size 0", "-hls_segment_type fmp4"} {
		if !strings.Contains(joined, want) {
			t.Errorf("引数に %q がない: %s", want, joined)
		}
	}
	if strings.Contains(joined, "vaapi") || strings.Contains(joined, "-f mpegts") || strings.Contains(joined, "0:d") {
		t.Errorf("ソフトウェアの録画に vaapi や -f mpegts は付けない: %s", joined)
	}
	if indexOf(args, "-ss") > indexOf(args, "-i") {
		t.Errorf("-ss は入力側に置いて高速にシークする: %s", joined)
	}
}

func TestShareKey(t *testing.T) {
	if k, ok := (Source{Kind: Live, ChannelID: 5}).ShareKey("720p"); !ok || k != "live:5:720p" {
		t.Errorf("ライブは放送局と画質で共有する: %q %v", k, ok)
	}
	if _, ok := (Source{Kind: Recorded, VideoFileID: 5}).ShareKey("720p"); ok {
		t.Error("録画は共有しない")
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		src Source
		ok  bool
	}{
		{Source{Kind: Live, ChannelID: 1}, true},
		{Source{Kind: Live}, false},
		{Source{Kind: Recorded, VideoFileID: 1, Position: 10}, true},
		{Source{Kind: Recorded, VideoFileID: 1, Position: -1}, false},
		{Source{Kind: "other"}, false},
	}
	for _, c := range cases {
		if err := c.src.Validate(); (err == nil) != c.ok {
			t.Errorf("%+v: err=%v", c.src, err)
		}
	}
}
