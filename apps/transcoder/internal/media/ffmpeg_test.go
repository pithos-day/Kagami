package media

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pithos-day/cm-detect/cmvprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
)

func indexOf(args []string, v string) int { return slices.Index(args, v) }

// liveWith は既定の再生の設定で、エンコーダーだけを変えたもの
func liveWith(encoder string) encoding.Live {
	l := encoding.Defaults().Live
	l.Encoder = encoder
	return l
}

func TestArgsVAAPILive(t *testing.T) {
	q, _ := FindQuality("720p")
	args := Encoder{VAAPIDevice: "/dev/dri/renderD128", Settings: liveWith(encoding.VAAPI)}.Args(Source{Kind: Live, ChannelID: 1}, q, Probes[0], ArgsOutputs{})
	joined := strings.Join(args, " ")

	for _, want := range []string{
		"-hwaccel vaapi",
		"-f mpegts -i pipe:0",
		"scale_vaapi=w=1280:h=720",
		"-c:v h264_vaapi",
		"-analyzeduration 1M -probesize 1M",
		"-g 60 -keyint_min 60",
		// 最初は 0.5 秒ごとにキーフレームを入れて短く切る（-hls_list_size 0 では短く切れない）
		"-force_key_frames 0,0.5,1,1.5,2,2.5,3,3.5,4",
		"-hls_init_time 0.5 -hls_list_size 6",
		"program_date_time",
		"-map 0:d? ",
		"-c:d copy -f hls",
		"-hls_segment_type mpegts -hls_segment_filename seg%06d.ts",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("引数に %q がない: %s", want, joined)
		}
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
	args := Encoder{Settings: liveWith(encoding.Software)}.Args(Source{Kind: Recorded, VideoFileID: 2, Position: 90.5}, q, Probes[1], ArgsOutputs{})
	joined := strings.Join(args, " ")

	for _, want := range []string{
		"-f mpegts -i pipe:0",
		"-map 0:d?",
		"-c:v libx264",
		"scale=854:480",
		"-hls_segment_type mpegts",
		"-analyzeduration 3M -probesize 4M",
		"-hls_playlist_type event",
		"-hls_list_size 0",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("引数に %q がない: %s", want, joined)
		}
	}
	// 位置は Range で合わせるので、ffmpeg ではシークしない
	if strings.Contains(joined, "-hls_init_time") || strings.Contains(joined, "-force_key_frames") {
		t.Errorf("録画はシークできるように全部のセグメントを残すので、最初を短く切らない: %s", joined)
	}
	if strings.Contains(joined, "vaapi") || strings.Contains(joined, "-ss") {
		t.Errorf("ソフトウェアの録画に vaapi や -ss は付けない: %s", joined)
	}
}

func TestArgsSubAudio(t *testing.T) {
	q, _ := FindQuality("720p")
	joined := strings.Join(Encoder{Settings: liveWith(encoding.Software)}.Args(Source{Kind: Live, ChannelID: 1, Audio: SubAudio}, q, Probes[0], ArgsOutputs{}), " ")
	if !strings.Contains(joined, "-dual_mono_mode sub") || !strings.Contains(joined, "-map 0:a:1") {
		t.Errorf("副音声は第 2 音声の右: %s", joined)
	}
	joined = strings.Join(Encoder{Settings: liveWith(encoding.Software)}.Args(Source{Kind: Live, ChannelID: 1}, q, Probes[0], ArgsOutputs{}), " ")
	if !strings.Contains(joined, "-dual_mono_mode main") || !strings.Contains(joined, "-map 0:a:0") {
		t.Errorf("既定は主音声: %s", joined)
	}
}

func TestShareKey(t *testing.T) {
	if k, ok := (Source{Kind: Live, ChannelID: 5, Audio: SubAudio}).ShareKey("720p"); !ok || k != "live:5:720p:sub" {
		t.Errorf("音声が違えば別の変換にする: %q", k)
	}
	if k, ok := (Source{Kind: Live, ChannelID: 5}).ShareKey("720p"); !ok || k != "live:5:720p:main" {
		t.Errorf("ライブは放送局と画質で共有する: %q %v", k, ok)
	}
	if k, _ := (Source{Kind: Live, ChannelID: 5, Ambient: true}).ShareKey("720p"); k != "live:5:720p:main" {
		t.Fatalf("流しておく再生は視聴と共有しない: %q", k)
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
		{Source{Kind: Live, ChannelID: 1, Audio: SubAudio}, true},
		{Source{Kind: Live, ChannelID: 1, Audio: "left"}, false},
	}
	for _, c := range cases {
		if err := c.src.Validate(); (err == nil) != c.ok {
			t.Errorf("%+v: err=%v", c.src, err)
		}
	}
}

func TestArgsFollowEncodingSettings(t *testing.T) {
	s := encoding.Defaults()
	s.Live.Profile, s.Live.Deinterlace, s.Live.Preset = "main", "none", "fast"
	s.Live.Qualities[1].VideoBitrate = 4500
	q, _ := QualitiesFor(s).Find("720p")
	if q.VideoBitrate != 4500 || q.Width != 1280 {
		t.Fatalf("設定のビットレートで、解像度はそのまま: %+v", q)
	}
	s.Live.Encoder = encoding.Software
	soft := strings.Join(Encoder{Settings: s.Live}.Args(Source{Kind: Live, ChannelID: 1}, q, Probes[0], ArgsOutputs{}), " ")
	for _, want := range []string{"-vf scale=1280:720,setsar=1", "-preset fast -profile:v main", "-b:v 4500k -maxrate 6000k -bufsize 9000k"} {
		if !strings.Contains(soft, want) {
			t.Fatalf("%q がない: %s", want, soft)
		}
	}
	s.Live.Encoder = encoding.VAAPI
	gpu := strings.Join(Encoder{Settings: s.Live}.Args(Source{Kind: Live, ChannelID: 1}, q, Probes[0], ArgsOutputs{}), " ")
	if !strings.Contains(gpu, "-vf scale_vaapi=w=1280:h=720 -c:v h264_vaapi -profile:v main") || strings.Contains(gpu, "-preset") {
		t.Fatalf("GPU は解除せず、プリセットも使わない: %s", gpu)
	}
	s.Live.Encoder, s.Live.Deinterlace = encoding.Software, "bwdif"
	soft = strings.Join(Encoder{Settings: s.Live}.Args(Source{Kind: Live, ChannelID: 1}, q, Probes[0], ArgsOutputs{}), " ")
	if !strings.Contains(soft, "-vf bwdif,scale=1280:720,setsar=1") {
		t.Fatalf("bwdif で解除する: %s", soft)
	}
}

func TestArgsThumbnails(t *testing.T) {
	q, _ := FindQuality("720p")
	gpu := strings.Join(Encoder{VAAPIDevice: "/dev/dri/renderD128", Settings: liveWith(encoding.VAAPI), Thumbnails: true}.
		Args(Source{Kind: Live, ChannelID: 1}, q, Probes[0], ArgsOutputs{Timeshift: true}), " ")
	for _, want := range []string{
		"-filter_complex [0:v:0]deinterlace_vaapi,split=2[main][thumb];[main]scale_vaapi=w=1280:h=720[v];[thumb]fps=1,scale_vaapi=w=320:h=180,hwdownload,format=nv12,setsar=1[t]",
		"-map [v] -map 0:a:0 -map 0:d?",
		"index.m3u8 -map [t] -c:v mjpeg",
		"-frame_pts 1 -atomic_writing 1 thumb%d.jpg",
	} {
		if !strings.Contains(gpu, want) {
			t.Errorf("GPU に %q がない: %s", want, gpu)
		}
	}
	if strings.Contains(gpu, "-vf") {
		t.Errorf("-filter_complex と -vf は一緒に使わない: %s", gpu)
	}
	// 巻き戻しに残さない変換（録画の再生）では書かない
	rec := strings.Join(Encoder{Settings: liveWith(encoding.Software), Thumbnails: true}.
		Args(Source{Kind: Recorded, VideoFileID: 2}, q, Probes[0], ArgsOutputs{}), " ")
	if strings.Contains(rec, "thumb") || !strings.Contains(rec, "-vf yadif,scale=1280:720,setsar=1") {
		t.Errorf("録画の再生: %s", rec)
	}
}

func TestArgsPrints(t *testing.T) {
	q, _ := FindQuality("720p")
	gpu := strings.Join(Encoder{VAAPIDevice: "/dev/dri/renderD128", Settings: liveWith(encoding.VAAPI), Thumbnails: true}.
		Args(Source{Kind: Live, ChannelID: 1}, q, Probes[0], ArgsOutputs{Timeshift: true, Prints: true}), " ")
	for _, want := range []string{
		"split=3[main][thumb][frame];",
		// GPU で小さくしてから取り出し、集めた CM の指紋と同じく CPU で面積の平均で縮める
		// コマと音はどちらも変換の始まり（時刻 0）から並べる
		"[frame]fps=10:start_time=0,scale_vaapi=w=320:h=180,hwdownload,format=nv12,scale=32:32:flags=area,format=gray[f]",
		"-map [f] -f rawvideo -fps_mode passthrough -flush_packets 1 pipe:3",
		"-af aresample=async=1:first_pts=0 -ac 1 -ar 8000 -f s16le -flush_packets 1 pipe:4",
	} {
		if !strings.Contains(gpu, want) {
			t.Errorf("GPU に %q がない: %s", want, gpu)
		}
	}
	// 縮小画像を書かないときも、映像を分ける
	soft := strings.Join(Encoder{Settings: liveWith(encoding.Software)}.Args(Source{Kind: Live, ChannelID: 1}, q, Probes[0], ArgsOutputs{Timeshift: true, Prints: true}), " ")
	if !strings.Contains(soft, "-filter_complex [0:v:0]yadif,split=2[main][frame];[main]scale=1280:720,setsar=1[v];[frame]fps=10:start_time=0,scale=32:32:flags=area,format=gray[f]") ||
		strings.Contains(soft, "-vf") {
		t.Errorf("CPU: %s", soft)
	}
}

// TestPrintsWithFFmpeg は ffmpeg で、ライブの変換と一緒に指紋のコマを FramesFD に、音を AudioFD に書く
func TestPrintsWithFFmpeg(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg がありません")
	}
	in, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "testsrc2=s=1440x1080:r=30000/1001:d=3", "-f", "lavfi", "-i", "sine=d=3",
		"-c:v", "mpeg2video", "-c:a", "aac", "-f", "mpegts", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	q, _ := FindQuality("480p")
	s := liveWith(encoding.Software)
	s.Preset = "ultrafast"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ar, aw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer ar.Close()
	cmd := exec.Command(ffmpeg, Encoder{Settings: s}.Args(Source{Kind: Live, ChannelID: 1}, q, Probes[1], ArgsOutputs{Timeshift: true, Prints: true})...)
	cmd.Dir = t.TempDir()
	cmd.Stdin = bytes.NewReader(in)
	cmd.ExtraFiles = []*os.File{w, aw}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	aw.Close()
	audio := make(chan []byte)
	go func() {
		b, _ := io.ReadAll(ar)
		audio <- b
	}()
	frames, _ := io.ReadAll(r)
	pcm := <-audio
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v: %s", err, stderr.String())
	}
	// 3 秒を 1 秒に 10 コマ
	if n := len(frames) / cmvprint.FrameBytes; len(frames)%cmvprint.FrameBytes != 0 || n < 28 || n > 31 {
		t.Fatalf("コマが %d バイト（%d コマ）", len(frames), n)
	}
	// 3 秒を 8000Hz の 16bit
	if n := len(pcm) / 2; n < 2.8*8000 || n > 3.2*8000 {
		t.Fatalf("音が %d サンプル", n)
	}
}

// TestThumbnailsWithFFmpeg は ffmpeg で、ライブの変換と一緒に 1 秒ごとの縮小画像を書く
func TestThumbnailsWithFFmpeg(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg がありません")
	}
	dir := t.TempDir()
	in, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "testsrc2=s=1440x1080:r=30000/1001:d=5", "-f", "lavfi", "-i", "sine=d=5",
		"-c:v", "mpeg2video", "-c:a", "aac", "-f", "mpegts", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	q, _ := FindQuality("480p")
	s := liveWith(encoding.Software)
	s.Preset = "ultrafast"
	cmd := exec.Command(ffmpeg, Encoder{Settings: s, Thumbnails: true}.Args(Source{Kind: Live, ChannelID: 1}, q, Probes[1], ArgsOutputs{Timeshift: true})...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(in)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for n := range 5 {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("thumb%d.jpg", n)))
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil || img.Bounds().Dx() != 320 || img.Bounds().Dy() != 180 {
			t.Fatalf("thumb%d: %v %v", n, err, img.Bounds())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, PlaylistName)); err != nil {
		t.Fatal("プレイリストがない")
	}
}

// TestAudioGapWithFFmpeg は放送の音声が数秒途切れても（受信を始めた直後など）、どのセグメントにも音声が入ることを確かめる。
// 映像だけのセグメントがあると、ブラウザはそこで再生が止まる
func TestAudioGapWithFFmpeg(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg がありません")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe がありません")
	}
	dir := t.TempDir()
	// 1.5〜5 秒の音声を抜いた（時刻はそのまま飛ぶ）TS
	in, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "testsrc2=s=1440x1080:r=30000/1001:d=8", "-f", "lavfi", "-i", "sine=d=8",
		"-af", "aselect='not(between(t,1.5,5))'",
		"-c:v", "mpeg2video", "-c:a", "aac", "-f", "mpegts", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	q, _ := FindQuality("480p")
	s := liveWith(encoding.Software)
	s.Preset = "ultrafast"
	cmd := exec.Command(ffmpeg, Encoder{Settings: s}.Args(Source{Kind: Live, ChannelID: 1}, q, Probes[1], ArgsOutputs{})...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(in)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	segments, _ := filepath.Glob(filepath.Join(dir, "seg*.ts"))
	if len(segments) < 5 {
		t.Fatalf("セグメントが少ない: %v", segments)
	}
	// 最後のセグメントは映像の端数だけのことがあるので見ない
	for _, seg := range segments[:len(segments)-1] {
		out, err := exec.Command(ffprobe, "-v", "error", "-select_streams", "a",
			"-show_entries", "packet=pts_time", "-of", "csv=p=0", seg).Output()
		if err != nil {
			t.Fatal(err)
		}
		if len(bytes.TrimSpace(out)) == 0 {
			t.Errorf("%s に音声がない", filepath.Base(seg))
		}
	}
}
