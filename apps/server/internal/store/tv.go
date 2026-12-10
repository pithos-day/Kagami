package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// TV はテレビにつないだ端末（ラズパイなど）で開く視聴用ページ。管理者が登録し、スマホから操作する。
// 電源・チャンネル・操作した人もここに残し、server を再起動しても見ていた番組を流し続ける

var (
	ErrTVNotFound    = errors.New("TV が見つかりません")
	ErrInvalidTVName = fmt.Errorf("TV の名前は 1〜%d 文字で、改行は使えません", maxNameLen)
)

const (
	// TV の音量の上限（%）
	MaxTVVolume = 100
	// 登録したばかりの TV の音量
	defaultTVVolume = 50
)

type TV struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// TokenHash は TV が持つトークンの SHA-256。ファイルが漏れてもそのまま TV にはなれない
	TokenHash string     `json:"tokenHash"`
	Settings  TVSettings `json:"settings"`
	// Power はスマホで TV をオンにしているか。オフのあいだは再生せず、チューナーも使わない
	Power bool `json:"power,omitempty"`
	// ChannelID は流しているチャンネル（オンのときだけ意味がある）
	ChannelID int64 `json:"channelId,omitempty"`
	// Recorded は流している録画。録画を流しているあいだは ChannelID は 0（どちらか一方だけ）
	Recorded *TVRecorded `json:"recorded,omitempty"`
	// OperatorID は最後にオンにしたか、チャンネルか録画を変えた人。視聴履歴と視聴中の表示はこの人に付く
	OperatorID string `json:"operatorId,omitempty"`
}

// TVRecorded は TV で流す録画。スマホの録画のページから「テレビで再生」で選ぶ
type TVRecorded struct {
	ID          int64 `json:"id"`
	VideoFileID int64 `json:"videoFileId"`
	// Name は録画の名前（リモコンに出す）
	Name string `json:"name"`
	// RequestedAt は選んだ時刻（Unix ミリ秒）。同じ録画を選び直したときも、TV が開き直すのに使う
	RequestedAt int64 `json:"requestedAt"`
}

// TVSettings は TV ごとの表示の設定。見る人ではなく TV に付ける
type TVSettings struct {
	// Volume は 0〜MaxTVVolume（%）
	Volume   int  `json:"volume"`
	Muted    bool `json:"muted,omitempty"`
	Captions bool `json:"captions,omitempty"`
	Comments bool `json:"comments,omitempty"`
}

// TVState は電源・チャンネルか録画・操作した人
type TVState struct {
	Power     bool
	ChannelID int64
	// Recorded を指定したら ChannelID は無視する（録画とチャンネルはどちらか一方だけ）
	Recorded   *TVRecorded
	OperatorID string
}

func validTVName(name string) bool {
	n := utf8.RuneCountInString(name)
	return n >= 1 && n <= maxNameLen && strings.TrimSpace(name) == name && !strings.ContainsAny(name, "\n\r")
}

func (v TVSettings) valid() bool { return v.Volume >= 0 && v.Volume <= MaxTVVolume }

// TVs は登録した順の TV
func (s *Store) TVs() []TV {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.d.TVs)
}

func (s *Store) TV(id string) (TV, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tv := s.findTVLocked(id); tv != nil {
		return *tv, true
	}
	return TV{}, false
}

func (s *Store) findTVLocked(id string) *TV {
	for i := range s.d.TVs {
		if s.d.TVs[i].ID == id {
			return &s.d.TVs[i]
		}
	}
	return nil
}

// CreateTV は TV を登録して、TV に渡すトークンを返す
func (s *Store) CreateTV(name string) (TV, string, error) {
	if !validTVName(name) {
		return TV{}, "", ErrInvalidTVName
	}
	token := newID(32)
	tv := TV{
		ID:        newID(8),
		Name:      name,
		TokenHash: tokenKey(token),
		// 実況コメントはプレイヤーと同じく、既定では流さない
		Settings: TVSettings{Volume: defaultTVVolume, Captions: true},
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.TVs = append(s.d.TVs, tv)
	return tv, token, s.saveLocked()
}

// TVByToken はトークンを持つ TV
func (s *Store) TVByToken(token string) (TV, bool) {
	if token == "" {
		return TV{}, false
	}
	key := tokenKey(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, tv := range s.d.TVs {
		if tv.TokenHash == key {
			return tv, true
		}
	}
	return TV{}, false
}

func (s *Store) RenameTV(id, name string) error {
	if !validTVName(name) {
		return ErrInvalidTVName
	}
	return s.updateTV(id, func(tv *TV) { tv.Name = name })
}

func (s *Store) DeleteTV(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.findTVLocked(id) == nil {
		return ErrTVNotFound
	}
	s.d.TVs = slices.DeleteFunc(s.d.TVs, func(tv TV) bool { return tv.ID == id })
	return s.saveLocked()
}

func (s *Store) SetTVSettings(id string, v TVSettings) error {
	if !v.valid() {
		return fmt.Errorf("音量は 0〜%d にしてください", MaxTVVolume)
	}
	return s.updateTV(id, func(tv *TV) { tv.Settings = v })
}

// SetTVState は電源・チャンネルか録画・操作した人を変える。オフにしたらチャンネル・録画・操作した人も消す
func (s *Store) SetTVState(id string, st TVState) error {
	if !st.Power {
		st = TVState{}
	}
	if st.Recorded != nil {
		r := *st.Recorded
		st.Recorded, st.ChannelID = &r, 0
	}
	return s.updateTV(id, func(tv *TV) {
		tv.Power, tv.ChannelID, tv.Recorded, tv.OperatorID = st.Power, st.ChannelID, st.Recorded, st.OperatorID
	})
}

func (s *Store) updateTV(id string, f func(*TV)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tv := s.findTVLocked(id)
	if tv == nil {
		return ErrTVNotFound
	}
	f(tv)
	return s.saveLocked()
}
