// Package media は再生元と画質の定義、ffmpeg の引数の組み立て、変換パイプラインを扱う。
package media

import (
	"fmt"
	"strconv"

	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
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
	// Follow は録画中のファイルを、伸びなくなるまで追いかけて読む（Recorded のとき）
	Follow bool `json:"follow,omitempty"`
	// 主音声か副音声か。空なら主音声
	Audio Audio `json:"audio,omitempty"`
	// Ambient はトップページのように、見る人が選んだのではなく流しておく再生。
	// チューナーが足りなければ視聴に譲り（session.Manager が止める）、視聴者としても数えない
	Ambient bool `json:"ambient,omitempty"`
}

// Audio は聞く音声。二か国語放送（デュアルモノ）なら左右のどちら、副音声が別にあればそれを選ぶ
type Audio string

const (
	MainAudio Audio = "main"
	SubAudio  Audio = "sub"
)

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
	if s.Ambient && s.Kind != Live {
		return fmt.Errorf("ambient はライブだけです")
	}
	if s.Follow && s.Kind != Recorded {
		return fmt.Errorf("follow は録画だけです")
	}
	if s.Audio != "" && s.Audio != MainAudio && s.Audio != SubAudio {
		return fmt.Errorf("audio は main か sub です: %q", s.Audio)
	}
	return nil
}

// ShareKey はパイプラインを共有してよい視聴をまとめるキー。
// 同じ放送局・画質のライブは 1 本の変換を共有する。録画は再生位置が人ごとに違うので共有しない。
func (s Source) ShareKey(quality string) (string, bool) {
	if s.Kind == Live {
		key := "live:" + strconv.FormatInt(s.ChannelID, 10) + ":" + quality + ":" + string(s.audio())
		return key, true
	}
	return "", false
}

func (s Source) audio() Audio {
	if s.Audio == SubAudio {
		return SubAudio
	}
	return MainAudio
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

const DefaultQuality = "1080p"

// QualitiesFor は設定のビットレートにした画質の一覧。名前と解像度は Qualities のまま
func QualitiesFor(s encoding.Settings) QualityList {
	list := make(QualityList, len(Qualities))
	for i, q := range Qualities {
		if b, ok := s.Quality(q.Name); ok {
			q.VideoBitrate, q.AudioBitrate = b.VideoBitrate, b.AudioBitrate
		}
		list[i] = q
	}
	return list
}

// QualityList は選べる画質
type QualityList []Quality

func (l QualityList) Find(name string) (Quality, bool) {
	for _, q := range l {
		if q.Name == name {
			return q, true
		}
	}
	return Quality{}, false
}

// FindQuality は既定のビットレートの画質
func FindQuality(name string) (Quality, bool) {
	return QualityList(Qualities).Find(name)
}
