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

// Args は ffmpeg の引数を組み立てる。input はライブなら pipe:0、録画なら EPGStation の動画 URL。
func (e Encoder) Args(src Source, q Quality, input string) []string {
	args := []string{"-hide_banner", "-loglevel", "warning", "-nostdin"}

	// 放送の TS は先頭が壊れていることが多い。解析の窓を広げ過ぎると開始が遅れるので、実測で決めた値にする
	args = append(args, "-fflags", "+discardcorrupt", "-analyzeduration", "3M", "-probesize", "4M")
	if src.Kind == Recorded && src.Position > 0 {
		args = append(args, "-ss", strconv.FormatFloat(src.Position, 'f', 3, 64))
	}
	if e.HWAccel == "vaapi" {
		args = append(args,
			"-hwaccel", "vaapi",
			"-hwaccel_device", e.VAAPIDevice,
			"-hwaccel_output_format", "vaapi",
		)
	}
	// 二か国語放送は主音声だけにする（デコーダーのオプションなので -i の前に置く）
	args = append(args, "-dual_mono_mode", "main")
	if src.Kind == Live {
		args = append(args, "-f", "mpegts")
	}
	args = append(args, "-i", input)

	args = append(args, "-map", "0:v:0", "-map", "0:a:0")
	if src.Kind == Live {
		// tsreadex が字幕を変換した ID3 timed metadata
		args = append(args, "-map", "0:d?")
	}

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

	args = append(args, "-f", "hls", "-hls_time", strconv.Itoa(SegmentSeconds))
	if src.Kind == Live {
		// 字幕の ID3 は fMP4 に入らないので、ライブは TS セグメントにする
		args = append(args, "-c:d", "copy", "-hls_segment_type", "mpegts", "-hls_segment_filename", "seg%06d.ts")
	} else {
		args = append(args,
			"-hls_segment_type", "fmp4",
			"-hls_fmp4_init_filename", "init.mp4",
			"-hls_segment_filename", "seg%06d.m4s",
		)
	}
	if src.Kind == Live {
		// ライブは直近だけを残す
		args = append(args, "-hls_list_size", "6", "-hls_flags", "delete_segments+independent_segments")
	} else {
		// 録画は変換済みの範囲を全部残して、その範囲ならシークできるようにする
		args = append(args, "-hls_list_size", "0", "-hls_playlist_type", "event", "-hls_flags", "independent_segments")
	}
	return append(args, PlaylistName)
}
