package archive

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// 番組の途中で予約して録画が始まったとき、その番組を視聴していて巻き戻し用のセグメント（タイムシフト）が残っていれば、
// 録画の前の部分としてそれを保存用の mp4 の先頭につなげる。EPGStation の TS には手を付けない
const (
	// 番組の開始からこれ以上遅れて始まった録画だけ、前を足す（普通の録画も数秒は遅れて始まる）
	prefixLateStart = 30 * time.Second
	// 巻き戻し用のセグメントの終わりが、録画の開始とこれ以上離れていたら使わない（間が抜けるため）
	prefixMaxGap = 15 * time.Second
	// これより短ければ足さない
	prefixMinLength = 5 * time.Second
	prefixFile      = "prefix.ts"
)

// Prefixes は視聴したときの巻き戻し用のセグメント（timeshift.Store）
type Prefixes interface {
	RunBefore(keys []string, from, to time.Time, maxGap time.Duration) (timeshift.Run, bool)
}

// SetPrefixes は、途中から始まった録画の前に、視聴したときの巻き戻し用のセグメントを足せるようにする
func (m *Manager) SetPrefixes(p Prefixes) { m.prefixes = p }

// prefix は mp4 の先頭につなげる TS。path が空なら足さない
type prefix struct {
	path string
	// 足す長さ（秒）。字幕の時刻もこれだけずらす
	duration float64
	// 録画の映像の大きさと画素の縦横比。足す部分をこれに合わせてからつなげる
	width, height int
	sar           string
}

func (p prefix) ok() bool { return p.path != "" }

// liveKeys はチャンネルの巻き戻し用のセグメントのキー（画質ごと。主音声だけ）
func liveKeys(channelID int64) []string {
	keys := make([]string, 0, len(media.Qualities))
	for _, q := range media.Qualities {
		key, _ := media.Source{Kind: media.Live, ChannelID: channelID}.ShareKey(q.Name)
		keys = append(keys, key)
	}
	return keys
}

// preparePrefix は録画中のファイルが番組の途中から始まっていれば、その前に視聴した分を dir に書き出す。
// 足せないとき（視聴していない、間が空いている、調べられない）は空を返し、いつもどおり録画だけをエンコードする
func (m *Manager) preparePrefix(ctx context.Context, req Request, videoURL, dir string) prefix {
	if m.prefixes == nil || !req.Follow || req.ChannelID <= 0 || req.ProgramStartAt <= 0 {
		return prefix{}
	}
	log := m.logger.With("recordedId", req.RecordedID)
	duration, err := fetchDuration(ctx, videoURL)
	if err != nil {
		log.Info("録画の長さが分からないので、前の部分は足しません", "err", err)
		return prefix{}
	}
	// 録画ファイルの先頭の放送時刻は、いまの長さから見積もる（1〜2 秒ずれることがある）
	fileStart := m.now().Add(-time.Duration(duration * float64(time.Second)))
	programStart := time.UnixMilli(req.ProgramStartAt)
	if fileStart.Sub(programStart) < prefixLateStart {
		return prefix{}
	}
	run, ok := m.prefixes.RunBefore(liveKeys(req.ChannelID), programStart, fileStart, prefixMaxGap)
	if !ok {
		log.Info("番組の途中から録画が始まりましたが、その前を視聴した分は残っていません", "fileStart", fileStart)
		return prefix{}
	}
	end := run.End
	if fileStart.Before(end) {
		end = fileStart
	}
	length := end.Sub(run.Start)
	if length < prefixMinLength {
		log.Info("視聴した分が短いので、前の部分は足しません", "seconds", length.Seconds())
		return prefix{}
	}
	width, height, sar, err := m.probeVideo(ctx, videoURL)
	if err != nil {
		log.Warn("録画の映像を調べられないので、前の部分は足しません", "err", err)
		return prefix{}
	}
	path := filepath.Join(dir, prefixFile)
	if err := writeRun(run, path); err != nil {
		_ = os.Remove(path)
		log.Warn("視聴した分を書き出せないので、前の部分は足しません", "err", err)
		return prefix{}
	}
	log.Info("番組の途中から始まった録画の前に、視聴した分を足します", "from", run.Start, "seconds", length.Seconds())
	return prefix{path: path, duration: length.Seconds(), width: width, height: height, sar: sar}
}

func writeRun(run timeshift.Run, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := run.WriteTo(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// probeVideo は録画の最初の映像の大きさと画素の縦横比（4:3 など）を調べる
func (m *Manager) probeVideo(ctx context.Context, url string) (int, int, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, m.tools.FFprobe, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height,sample_aspect_ratio", "-of", "json", url).Output()
	if err != nil {
		return 0, 0, "", err
	}
	return parseVideoProbe(out)
}

func parseVideoProbe(b []byte) (int, int, string, error) {
	var body struct {
		Streams []struct {
			Width  int    `json:"width"`
			Height int    `json:"height"`
			SAR    string `json:"sample_aspect_ratio"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		return 0, 0, "", err
	}
	if len(body.Streams) == 0 || body.Streams[0].Width <= 0 || body.Streams[0].Height <= 0 {
		return 0, 0, "", fmt.Errorf("映像がありません")
	}
	s := body.Streams[0]
	// 4:3 は setsar の 4/3 にする。分からなければ正方形の画素とみなす
	sar := "1"
	if n, d, ok := strings.Cut(s.SAR, ":"); ok {
		if a, err := strconv.Atoi(n); err == nil && a > 0 {
			if b, err := strconv.Atoi(d); err == nil && b > 0 {
				sar = n + "/" + d
			}
		}
	}
	return s.Width, s.Height, sar, nil
}

// prefixInput は足す TS を、足す長さで切って読む入力（最初の入力 0 になる）
func (p prefix) input() []string {
	return []string{"-f", "mpegts", "-t", strconv.FormatFloat(p.duration, 'f', 3, 64), "-i", p.path}
}

const stereo48k = "aformat=sample_rates=48000:channel_layouts=stereo"

// videoFilter は足す部分（入力 0）を録画の大きさに合わせ、録画（入力 1、インターレース解除）の前につなげる
func (p prefix) videoFilter() string {
	return fmt.Sprintf("[0:v:0]scale=%d:%d,setsar=%s[pv];[1:v:0]yadif[mv];"+
		"[0:a:0]%s[pa];[1:a:0]%s[ma];[pv][pa][mv][ma]concat=n=2:v=1:a=1[v][a]",
		p.width, p.height, p.sar, stereo48k, stereo48k)
}

// subAudioFilter は副音声の前に、足す部分の音声（視聴していた音声）をつなげる
func (p prefix) subAudioFilter() string {
	return fmt.Sprintf("[0:a:0]%s[pa];[1:a:1]%s[ma];[pa][ma]concat=n=2:v=0:a=1[a]", stereo48k, stereo48k)
}
