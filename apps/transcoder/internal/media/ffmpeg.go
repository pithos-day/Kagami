package media

import (
	"strconv"
	"strings"

	"github.com/pithos-day/cm-detect/cmprint"
	"github.com/pithos-day/cm-detect/cmvprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// SegmentSeconds は HLS のセグメント長。GOP もこれに合わせて、各セグメントをキーフレームから始める
const SegmentSeconds = 2

// ライブは最初の数本を短く切って、早く再生を始められるようにする。
// ffmpeg は最初の hls_list_size 本ほどを -hls_init_time の長さで切る（-hls_list_size 0 だと無視する）ので、
// プレイリストには直近の liveListSize 本だけを残す。セグメントは消さず、timeshift が番号で数えて取り込む
const (
	initSegmentSeconds = 0.5
	liveListSize       = 6
)

// initKeyFrames は最初の短いセグメントを切れるように入れるキーフレームの時刻（秒）。
// ffmpeg が短く切る本数は liveListSize 前後なので、少し多めに入れる
func initKeyFrames() string {
	var times []string
	for i := range liveListSize + 3 {
		times = append(times, strconv.FormatFloat(float64(i)*initSegmentSeconds, 'f', -1, 64))
	}
	return strings.Join(times, ",")
}

// Probe は ffmpeg が入力を解析する長さ（-analyzeduration はマイクロ秒、-probesize はバイト）。
// 短いほど早く始まるが、放送の TS は先頭が壊れていることが多く、短すぎると解析しきれずに止まることがある
type Probe struct {
	Duration string
	Size     string
}

// Probes は短い順。解析しきれずに準備ができる前に ffmpeg が止まったら、次の長さでやり直す
// （3M・4M は以前の固定の値で、実測で決めたもの）
var Probes = []Probe{
	{Duration: "1M", Size: "1M"},
	{Duration: "3M", Size: "4M"},
}

// PlaylistName は出力するプレイリストのファイル名
const PlaylistName = "index.m3u8"

// 縮小画像の大きさ（16:9）。1 枚ずつ作る画像と同じにする
const thumbnailSize = "320:180"

type Encoder struct {
	VAAPIDevice string
	// 再生の変換設定（エンコーダーは GPU を使えるか確かめたあとのもの）。空なら既定の値
	Settings encoding.Live
	// Thumbnails なら、巻き戻し用の変換で再生バーの縮小画像も書く
	Thumbnails bool
}

func (e Encoder) settings() encoding.Live {
	if e.Settings.Encoder == "" {
		return encoding.Defaults().Live
	}
	return e.Settings
}

// AudioGapFilter は音声の途切れを無音で埋め、最初の音声が映像より遅れて始まるときも頭を無音で補うフィルター
const AudioGapFilter = "aresample=async=1:first_pts=0"

// DeinterlaceFilter は CPU で変換するときの、インターレース解除のフィルター（後ろにつなぐ , まで）。none なら空
func DeinterlaceFilter(mode string) string {
	if mode == "none" {
		return ""
	}
	return mode + ","
}

// FramesFD・AudioFD は CM の指紋にするコマと音（Args の prints）を書くファイル記述子（exec.Cmd の ExtraFiles の 1 つ目と 2 つ目）
const (
	FramesFD = 3
	AudioFD  = 4
)

// ArgsOutputs は、Args が HLS のほかに書かせるもの
type ArgsOutputs struct {
	// Timeshift は巻き戻し用に残す変換か。Encoder の Thumbnails のときに縮小画像も書く
	Timeshift bool
	// Prints は CM の指紋にするコマと音を FramesFD と AudioFD に書くか
	Prints bool
}

// Args は ffmpeg の引数を組み立てる。入力は tsreadex を通した TS を標準入力で受ける。
// out.Timeshift なら（巻き戻し用に残す変換）、Thumbnails のときに縮小画像も書く。
// out.Prints なら、CM の指紋にするコマ（1 秒に cmvprint.LiveFPS コマの cmvprint.Size 四方のグレー）を FramesFD に、
// 音（cmprint.SampleRate のモノラルの 16bit）を AudioFD に書く。セグメントができるのを待たずに CM を見つけるため、エンコードする前の映像と音から分けて取り出す。
// コマと音には時刻が付かないので、どちらも変換の始まり（時刻 0）から並べる（コマは start_time、音は first_pts で 0 から埋める）。
// こうすると、コマの時刻をセグメントに合わせれば、音の時刻も決まる
func (e Encoder) Args(src Source, q Quality, probe Probe, out ArgsOutputs) []string {
	s := e.settings()
	thumbnails := e.Thumbnails && out.Timeshift
	args := []string{"-hide_banner", "-loglevel", "warning", "-nostdin"}

	args = append(args, "-fflags", "+discardcorrupt", "-analyzeduration", probe.Duration, "-probesize", probe.Size)
	if s.Encoder == encoding.VAAPI {
		args = append(args,
			"-hwaccel", "vaapi",
			"-hwaccel_device", e.VAAPIDevice,
			"-hwaccel_output_format", "vaapi",
		)
	}
	// tsreadex が第 2 音声を必ず用意する（なければ第 1 音声の複製）。
	// 主音声は第 1 音声の左、副音声は第 2 音声の右を聞く。デュアルモノでなければ dual_mono_mode は効かない
	// （デコーダーのオプションなので -i の前に置く）
	audioIndex, dualMono := "0:a:0", "main"
	if src.audio() == SubAudio {
		audioIndex, dualMono = "0:a:1", "sub"
	}
	args = append(args, "-dual_mono_mode", dualMono)
	args = append(args, "-f", "mpegts", "-i", "pipe:0")

	gop := strconv.Itoa(SegmentSeconds * 30)
	vb := strconv.Itoa(q.VideoBitrate) + "k"
	maxrate := strconv.Itoa(q.VideoBitrate*4/3) + "k"
	bufsize := strconv.Itoa(q.VideoBitrate*2) + "k"
	size := strconv.Itoa(q.Width) + ":" + strconv.Itoa(q.Height)

	// インターレース解除と、再生の大きさへの縮小・縮小画像への縮小
	var deinterlace, scale, thumbnail, frame string
	// 指紋のコマは、集めた CM の指紋（CPU で元の大きさから縮める）とそろえて、最後は CPU で面積の平均で縮める
	frameScale := "scale=" + strconv.Itoa(cmvprint.Size) + ":" + strconv.Itoa(cmvprint.Size) + ":flags=area,format=gray"
	if s.Encoder == encoding.VAAPI {
		// GPU の解除は 1 種類だけ。縮小画像は GPU で小さくしてから取り出す
		if s.Deinterlace != "none" {
			deinterlace = "deinterlace_vaapi,"
		}
		scale = "scale_vaapi=w=" + strconv.Itoa(q.Width) + ":h=" + strconv.Itoa(q.Height)
		thumbnail = "scale_vaapi=w=320:h=180,hwdownload,format=nv12,setsar=1"
		frame = "scale_vaapi=w=320:h=180,hwdownload,format=nv12," + frameScale
	} else {
		deinterlace = DeinterlaceFilter(s.Deinterlace)
		scale = "scale=" + size + ",setsar=1"
		thumbnail = "scale=" + thumbnailSize + ",setsar=1"
		frame = frameScale
	}
	// 解除した映像を分けて、縮小画像（1 秒ごと。ファイル名は先頭からの秒数）と指紋のコマにする
	labels, chains := []string{"[main]"}, []string{"[main]" + scale + "[v]"}
	if thumbnails {
		labels, chains = append(labels, "[thumb]"), append(chains, "[thumb]fps=1,"+thumbnail+"[t]")
	}
	if out.Prints {
		labels = append(labels, "[frame]")
		chains = append(chains, "[frame]fps="+strconv.Itoa(cmvprint.LiveFPS)+":start_time=0,"+frame+"[f]")
	}
	// 0:d は tsreadex が字幕を変換した ID3 timed metadata
	if len(labels) > 1 {
		graph := "[0:v:0]" + deinterlace + "split=" + strconv.Itoa(len(labels)) + strings.Join(labels, "") + ";" + strings.Join(chains, ";")
		args = append(args,
			"-filter_complex", graph,
			"-map", "[v]", "-map", audioIndex, "-map", "0:d?",
		)
	} else {
		args = append(args, "-map", "0:v:0", "-map", audioIndex, "-map", "0:d?", "-vf", deinterlace+scale)
	}
	if s.Encoder == encoding.VAAPI {
		// プリセットは libx264 のものなので使わない
		args = append(args, "-c:v", "h264_vaapi", "-profile:v", s.Profile)
	} else {
		args = append(args, "-c:v", "libx264", "-preset", s.Preset, "-profile:v", s.Profile, "-pix_fmt", "yuv420p")
	}
	args = append(args,
		"-b:v", vb, "-maxrate", maxrate, "-bufsize", bufsize,
		"-g", gop, "-keyint_min", gop,
	)
	if src.Kind == Live {
		args = append(args, "-force_key_frames", initKeyFrames())
	}
	// 放送の音声が途切れた区間（受信を始めた直後に数秒ないことがある）は無音で埋める。
	// 映像だけのセグメントがあると、ブラウザは映像と音声がそろった区間しか再生できず、そこで止まる
	args = append(args,
		"-af", AudioGapFilter,
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", strconv.Itoa(q.AudioBitrate)+"k",
	)

	// 字幕の ID3 は fMP4 に入らないので、TS セグメントにする
	args = append(args,
		"-c:d", "copy",
		"-f", "hls",
		"-hls_time", strconv.Itoa(SegmentSeconds),
		"-hls_segment_type", "mpegts",
		"-hls_segment_filename", "seg%06d.ts",
	)
	if src.Kind == Live {
		// ライブはセグメントを消さずに書き続け、timeshift が取り込んで巻き戻せるように残す。
		// 時刻（PROGRAM-DATE-TIME）を付けて、どの放送時刻のセグメントかを分かるようにする
		args = append(args,
			"-hls_init_time", strconv.FormatFloat(initSegmentSeconds, 'f', -1, 64),
			"-hls_list_size", strconv.Itoa(liveListSize),
			"-hls_flags", "independent_segments+program_date_time",
		)
	} else {
		// 録画は変換済みの範囲を全部残して、その範囲ならシークできるようにする
		args = append(args, "-hls_list_size", "0", "-hls_playlist_type", "event", "-hls_flags", "independent_segments")
	}
	args = append(args, PlaylistName)
	if thumbnails {
		// 書きかけを timeshift が取り込まないよう、書き終えてから名前を付ける
		args = append(args, "-map", "[t]", "-c:v", "mjpeg", "-q:v", "5",
			"-f", "image2", "-frame_pts", "1", "-atomic_writing", "1", timeshift.ThumbnailPattern)
	}
	if out.Prints {
		// 1 コマごとに書き出す（溜めると、コマが届くのが数秒遅れる）
		args = append(args, "-map", "[f]", "-f", "rawvideo", "-fps_mode", "passthrough", "-flush_packets", "1",
			"pipe:"+strconv.Itoa(FramesFD))
		args = append(args, "-map", audioIndex, "-af", AudioGapFilter, "-ac", "1", "-ar", strconv.Itoa(cmprint.SampleRate),
			"-f", "s16le", "-flush_packets", "1", "pipe:"+strconv.Itoa(AudioFD))
	}
	return args
}
