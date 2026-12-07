package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/epgstation"
	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// 録画の TS は字幕を tsreadex に通すため、ffmpeg の -ss ではなく HTTP の Range でバイト位置から読む。
// バイト位置は平均ビットレートからの概算なので、読んだ先の PCR で実際の時刻を確かめて位置を補正する。

const (
	// PCR を探すために読む量。PCR は 0.1 秒以内の間隔で入っているので十分
	probeBytes = 512 * 1024
	// この秒数以内に収まれば補正をやめる
	seekTolerance = 1.0
	seekAttempts  = 3
	pcrHz         = 90000
	pcrWrap       = int64(1) << 33
)

// openRecorded は録画を position 秒の付近から読み始め、実際の開始位置（秒）を返す。
// follow なら、録画中で伸びていくファイルを伸びなくなるまで読み続ける
func (rt Runtime) openRecorded(ctx context.Context, videoFileID int64, position float64, follow bool) (io.ReadCloser, float64, error) {
	url := rt.EPGStationURL + "/api/videos/" + strconv.FormatInt(videoFileID, 10)

	offset, start := int64(0), 0.0
	if position > 0 {
		var err error
		offset, start, err = rt.seekRecorded(ctx, url, position)
		if err != nil {
			return nil, 0, err
		}
	}
	body, _, err := readRange(ctx, url, offset, -1)
	if err != nil {
		return nil, 0, err
	}
	if follow {
		return newFollowReader(ctx, url, body, offset, rt.recordingFinished(videoFileID)), start, nil
	}
	return body, start, nil
}

// OpenRecordedAt は録画を position 秒の付近から最後まで読み、実際の開始位置（秒）を返す（クリップを切り出すのに使う）
func (rt Runtime) OpenRecordedAt(ctx context.Context, videoFileID int64, position float64) (io.ReadCloser, float64, error) {
	return rt.openRecorded(ctx, videoFileID, position, false)
}

// FollowRecording は録画中のファイルを先頭から、録画が終わるまで追いかけて読む（保存用の mp4 を録画中に作るのに使う）
func (rt Runtime) FollowRecording(ctx context.Context, videoFileID int64) (io.ReadCloser, error) {
	body, _, err := rt.openRecorded(ctx, videoFileID, 0, true)
	return body, err
}

// RecordingFinished は videoFileID の録画が終わったか。分からないときは false
func (rt Runtime) RecordingFinished(ctx context.Context, videoFileID int64) bool {
	return rt.recordingFinished(videoFileID)(ctx)
}

// recordingFinished は、videoFileID の録画が終わったかを EPGStation の録画中の一覧で確かめる関数を返す。
// 分からないとき（EPGStation に届かないなど）は終わっていないとみなす
func (rt Runtime) recordingFinished(videoFileID int64) func(ctx context.Context) bool {
	return func(ctx context.Context) bool {
		recs, err := rt.Recordings(ctx)
		if err != nil {
			return false
		}
		for _, r := range recs {
			if r.VideoFileID == videoFileID {
				return false
			}
		}
		return true
	}
}

// Recording は EPGStation で録画中の番組のうち、TS のファイルがあるもの
type Recording struct {
	ChannelID   int64
	VideoFileID int64
}

// Recordings は EPGStation で録画中の番組
func (rt Runtime) Recordings(ctx context.Context) ([]Recording, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rt.EPGStationURL+"/api/recording?isHalfWidth=true&limit=100", nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("EPGStation: %s", res.Status)
	}
	var body struct {
		Records []struct {
			ChannelID  int64 `json:"channelId"`
			VideoFiles []struct {
				ID   int64  `json:"id"`
				Type string `json:"type"`
			} `json:"videoFiles"`
		} `json:"records"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	var out []Recording
	for _, r := range body.Records {
		for _, f := range r.VideoFiles {
			if f.Type == "ts" {
				out = append(out, Recording{ChannelID: r.ChannelID, VideoFileID: f.ID})
				break
			}
		}
	}
	return out, nil
}

// recordedClock は録画の TS で時刻からバイト位置を見積もるための値。ok が false なら時刻が分からない
type recordedClock struct {
	duration float64
	size     int64
	pid      int
	first    int64
	ok       bool
}

// readClock は録画の長さ・大きさと、先頭の PCR を読む
func readClock(ctx context.Context, url string) (recordedClock, error) {
	duration, err := epgstation.VideoDuration(ctx, url)
	if err != nil {
		return recordedClock{}, err
	}
	head, size, err := readChunk(ctx, url, 0)
	if err != nil {
		return recordedClock{}, err
	}
	pid, first, ok := firstPCR(head, -1)
	return recordedClock{
		duration: duration,
		size:     size,
		pid:      pid,
		first:    first,
		ok:       ok && duration > 0 && size > probeBytes,
	}, nil
}

func (rt Runtime) seekRecorded(ctx context.Context, url string, position float64) (int64, float64, error) {
	clock, err := readClock(ctx, url)
	if err != nil {
		return 0, 0, err
	}
	return seekWithClock(ctx, url, clock, position)
}

// seekWithClock は position 秒のバイト位置を、平均ビットレートで見積もってから PCR で補正して探す
func seekWithClock(ctx context.Context, url string, clock recordedClock, position float64) (int64, float64, error) {
	if !clock.ok {
		// 時刻が分からないときは先頭から再生する
		return 0, 0, nil
	}
	bytesPerSecond := float64(clock.size) / clock.duration
	offset := clampOffset(int64(position*bytesPerSecond), clock.size)
	start := 0.0
	for range seekAttempts {
		chunk, _, err := readChunk(ctx, url, offset)
		if err != nil {
			return 0, 0, err
		}
		_, pcr, ok := firstPCR(chunk, clock.pid)
		if !ok {
			return offset, position, nil
		}
		start = float64((pcr-clock.first+pcrWrap)%pcrWrap) / pcrHz
		if math.Abs(start-position) <= seekTolerance {
			break
		}
		offset = clampOffset(offset+int64((position-start)*bytesPerSecond), clock.size)
	}
	return offset, start, nil
}

func clampOffset(offset, size int64) int64 {
	offset = min(max(offset, 0), size-probeBytes)
	return offset / mpegts.PacketSize * mpegts.PacketSize
}

func readChunk(ctx context.Context, url string, offset int64) ([]byte, int64, error) {
	body, size, err := readRange(ctx, url, offset, probeBytes)
	if err != nil {
		return nil, 0, err
	}
	defer body.Close()
	b, err := io.ReadAll(io.LimitReader(body, probeBytes))
	return b, size, err
}

// readRange は offset から length バイト（-1 なら最後まで）を読み、ファイル全体の大きさも返す
func readRange(ctx context.Context, url string, offset, length int64) (io.ReadCloser, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	end := ""
	if length > 0 {
		end = strconv.FormatInt(offset+length-1, 10)
	}
	req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-"+end)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("EPGStation に接続できません: %w", err)
	}
	if res.StatusCode != http.StatusPartialContent {
		res.Body.Close()
		return nil, 0, fmt.Errorf("録画を読めません（%d）", res.StatusCode)
	}
	size, err := totalSize(res.Header.Get("Content-Range"))
	if err != nil {
		res.Body.Close()
		return nil, 0, err
	}
	return res.Body, size, nil
}

// totalSize は "bytes 0-99/1234" の 1234 を返す
func totalSize(contentRange string) (int64, error) {
	_, total, ok := strings.Cut(contentRange, "/")
	if !ok {
		return 0, errors.New("Content-Range がありません")
	}
	return strconv.ParseInt(total, 10, 64)
}

// firstPCR は TS の中で最初の PCR（90kHz）を探す。pid が -1 なら PID を問わず、見つけた PID も返す
func firstPCR(b []byte, pid int) (int, int64, bool) {
	start := syncOffset(b)
	if start < 0 {
		return 0, 0, false
	}
	for i := start; i+mpegts.PacketSize <= len(b); i += mpegts.PacketSize {
		p := b[i : i+mpegts.PacketSize]
		if p[0] != mpegts.SyncByte {
			continue
		}
		packetPID := mpegts.PID(p)
		hasAdaptation := p[3]&0x20 != 0
		if !hasAdaptation || p[4] < 7 || p[5]&0x10 == 0 || (pid >= 0 && packetPID != pid) {
			continue
		}
		base := int64(p[6])<<25 | int64(p[7])<<17 | int64(p[8])<<9 | int64(p[9])<<1 | int64(p[10])>>7
		return packetPID, base, true
	}
	return 0, 0, false
}

// syncOffset は 188 バイトおきに同期バイトが並ぶ位置を探す（Range の途中から読んだときのため）
func syncOffset(b []byte) int {
	for i := 0; i < mpegts.PacketSize && i+mpegts.PacketSize*2 < len(b); i++ {
		if b[i] == mpegts.SyncByte && b[i+mpegts.PacketSize] == mpegts.SyncByte && b[i+mpegts.PacketSize*2] == mpegts.SyncByte {
			return i
		}
	}
	return -1
}
