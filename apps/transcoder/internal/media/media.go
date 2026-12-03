// Package media は再生元と画質の定義、ffmpeg の引数の組み立て、変換パイプラインを扱う。
package media

import (
	"fmt"
	"strconv"
)

type SourceKind string

const (
	Live     SourceKind = "live"
	Recorded SourceKind = "recorded"
)

type Source struct {
	Kind SourceKind `json:"kind"`
	// Live のとき。EPGStation の channelId は Mirakurun のサービス ID と同じ
	ChannelID int64 `json:"channelId,omitempty"`
	// Recorded のとき
	VideoFileID int64 `json:"videoFileId,omitempty"`
	// Recorded の再生開始位置（秒）
	Position float64 `json:"position,omitempty"`
}

func (s Source) Validate() error {
	switch s.Kind {
	case Live:
		if s.ChannelID <= 0 {
			return fmt.Errorf("channelId がありません")
		}
	case Recorded:
		if s.VideoFileID <= 0 {
			return fmt.Errorf("videoFileId がありません")
		}
		if s.Position < 0 {
			return fmt.Errorf("position は 0 以上です")
		}
	default:
		return fmt.Errorf("kind は live か recorded です: %q", s.Kind)
	}
	return nil
}

// ShareKey はパイプラインを共有してよい視聴をまとめるキー。
// 同じ放送局・画質のライブは 1 本の変換を共有する。録画は再生位置が人ごとに違うので共有しない。
func (s Source) ShareKey(quality string) (string, bool) {
	if s.Kind == Live {
		return "live:" + strconv.FormatInt(s.ChannelID, 10) + ":" + quality, true
	}
	return "", false
}

type Quality struct {
	Name         string `json:"name"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	VideoBitrate int    `json:"videoBitrateKbps"`
	AudioBitrate int    `json:"audioBitrateKbps"`
}

var Qualities = []Quality{
	{Name: "1080p", Width: 1920, Height: 1080, VideoBitrate: 6000, AudioBitrate: 192},
	{Name: "720p", Width: 1280, Height: 720, VideoBitrate: 3000, AudioBitrate: 192},
	{Name: "480p", Width: 854, Height: 480, VideoBitrate: 1200, AudioBitrate: 128},
}

const DefaultQuality = "720p"

func FindQuality(name string) (Quality, bool) {
	for _, q := range Qualities {
		if q.Name == name {
			return q, true
		}
	}
	return Quality{}, false
}
