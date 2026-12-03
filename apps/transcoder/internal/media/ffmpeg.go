package media

import (
	"strconv"
)

// SegmentSeconds は HLS のセグメント長。GOP もこれに合わせて、各セグメントをキーフレームから始める
const SegmentSeconds = 2

// PlaylistName は出力するプレイリストのファイル名
const PlaylistName = "index.m3u8"

type Encoder struct {
	HWAccel     string // vaapi か software
	VAAPIDevice string
}

// Args は ffmpeg の引数を組み立てる。入力は tsreadex を通した TS を標準入力で受ける。
func (e Encoder) Args(src Source, q Quality) []string {
	args := []string{"-hide_banner", "-loglevel", "warning", "-nostdin"}

	// 放送の TS は先頭が壊れていることが多い。解析の窓を広げ過ぎると開始が遅れるので、実測で決めた値にする
	args = append(args, "-fflags", "+discardcorrupt", "-analyzeduration", "3M", "-probesize", "4M")
	if e.HWAccel == "vaapi" {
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

	// 0:d は tsreadex が字幕を変換した ID3 timed metadata
	args = append(args, "-map", "0:v:0", "-map", audioIndex, "-map", "0:d?")

	gop := strconv.Itoa(SegmentSeconds * 30)
	vb := strconv.Itoa(q.VideoBitrate) + "k"
	maxrate := strconv.Itoa(q.VideoBitrate*4/3) + "k"
	bufsize := strconv.Itoa(q.VideoBitrate*2) + "k"
	size := strconv.Itoa(q.Width) + ":" + strconv.Itoa(q.Height)

	if e.HWAccel == "vaapi" {
		args = append(args,
			"-vf", "deinterlace_vaapi,scale_vaapi=w="+strconv.Itoa(q.Width)+":h="+strconv.Itoa(q.Height),
			"-c:v", "h264_vaapi", "-profile:v", "high",
		)
	} else {
		args = append(args,
			"-vf", "yadif,scale="+size+",setsar=1",
			"-c:v", "libx264", "-preset", "veryfast", "-profile:v", "high", "-pix_fmt", "yuv420p",
		)
	}
	args = append(args,
		"-b:v", vb, "-maxrate", maxrate, "-bufsize", bufsize,
		"-g", gop, "-keyint_min", gop,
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
		args = append(args, "-hls_list_size", "0", "-hls_flags", "independent_segments+program_date_time")
	} else {
		// 録画は変換済みの範囲を全部残して、その範囲ならシークできるようにする
		args = append(args, "-hls_list_size", "0", "-hls_playlist_type", "event", "-hls_flags", "independent_segments")
	}
	return append(args, PlaylistName)
}
