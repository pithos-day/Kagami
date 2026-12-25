package store

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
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
	// Preferences は TV の外観設定（実況コメントの見た目、CM の間の音量など）。
	// キーと値はユーザーの表示の設定（Preferences）と同じで、保存した項目だけを持つ（ないものは画面が既定にする）
	Preferences map[string]string `json:"preferences,omitempty"`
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
	// Audio は聞く音声。空なら主音声、TVSubAudio なら副音声。
	// 流すものに合わせて選ぶので、チャンネルか録画を変えたときとオフにしたときに主音声へ戻す（SetTVState）
	Audio string `json:"audio,omitempty"`
	// Quality は変換して流すときの画質の名前（720p など）。空なら既定の画質。
	// 選べる画質は変えられるので、なくなった名前なら視聴用ページが既定の画質にする
	Quality string `json:"quality,omitempty"`
}

// TVSubAudio は副音声を聞くときの TVSettings.Audio
const TVSubAudio = "sub"

// MaxTVQualityLen は画質の名前の長さの上限
const MaxTVQualityLen = 64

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

// check は保存してよい設定でなければ、その理由を返す
func (v TVSettings) check() error {
	if v.Volume < 0 || v.Volume > MaxTVVolume {
		return fmt.Errorf("音量は 0〜%d にしてください", MaxTVVolume)
	}
	if v.Audio != "" && v.Audio != TVSubAudio {
		return errors.New("音声が正しくありません")
	}
	if len(v.Quality) > MaxTVQualityLen {
		return errors.New("画質が正しくありません")
	}
	return nil
}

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

// tvPreferenceKeys は TV の外観設定にしてよい項目。ユーザーの表示の設定のうち、TV の画面に効くものだけ
var tvPreferenceKeys = map[string]bool{
	"kagami.commentAppearance":  true,
	"kagami.player.cmDetection": true,
	"kagami.player.cmEffect":    true,
	"kagami.player.autoSkipCm":  true,
	"kagami.player.clock":       true,
}

// tvOnlyPreferenceValidators は TV にだけある外観設定と、値の確かめ方
var tvOnlyPreferenceValidators = map[string]func(string) bool{
	// TV の映像が、再生している位置より遅れて画面に出る時間（ミリ秒）。手元の画面で TV と同じ場面を流すときに引く
	"kagami.tv.syncDelay": integerIn(-1000, 3000),
}

// tvPreferenceValidator は TV の外観設定にしてよい項目の値の確かめ方。してよくない項目なら ok が false
func tvPreferenceValidator(key string) (check func(string) bool, ok bool) {
	if check, ok := tvOnlyPreferenceValidators[key]; ok {
		return check, true
	}
	if !tvPreferenceKeys[key] {
		return nil, false
	}
	check, ok = preferenceValidators[key]
	return check, ok
}

func integerIn(lo, hi int) func(string) bool {
	return func(v string) bool {
		n, err := strconv.Atoi(v)
		return err == nil && n >= lo && n <= hi
	}
}

// SetTVPreference は TV の外観設定を 1 項目だけ保存する。値の確かめ方はユーザーの表示の設定と同じ
func (s *Store) SetTVPreference(id, key, value string) error {
	check, ok := tvPreferenceValidator(key)
	if !ok || len(value) > maxPreferenceLen || !check(value) {
		return ErrInvalidPreference
	}
	// TVs・TV が返した TV と map を分け合わないよう、作り直して入れ替える
	return s.updateTV(id, func(tv *TV) {
		next := maps.Clone(tv.Preferences)
		if next == nil {
			next = map[string]string{}
		}
		next[key] = value
		tv.Preferences = next
	})
}

// DeleteTVPreference は TV の外観設定の 1 項目を既定に戻す
func (s *Store) DeleteTVPreference(id, key string) error {
	if _, ok := tvPreferenceValidator(key); !ok {
		return ErrInvalidPreference
	}
	return s.updateTV(id, func(tv *TV) {
		next := maps.Clone(tv.Preferences)
		delete(next, key)
		tv.Preferences = next
	})
}

func (s *Store) SetTVSettings(id string, v TVSettings) error {
	if err := v.check(); err != nil {
		return err
	}
	return s.updateTV(id, func(tv *TV) { tv.Settings = v })
}

// SetTVState は電源・チャンネルか録画・操作した人を変える。オフにしたらチャンネル・録画・操作した人も消す。
// 流すものが変わったら、音声は主音声に戻す
func (s *Store) SetTVState(id string, st TVState) error {
	if !st.Power {
		st = TVState{}
	}
	if st.Recorded != nil {
		r := *st.Recorded
		st.Recorded, st.ChannelID = &r, 0
	}
	return s.updateTV(id, func(tv *TV) {
		if tv.ChannelID != st.ChannelID || !sameTVRecorded(tv.Recorded, st.Recorded) {
			tv.Settings.Audio = ""
		}
		tv.Power, tv.ChannelID, tv.Recorded, tv.OperatorID = st.Power, st.ChannelID, st.Recorded, st.OperatorID
	})
}

func sameTVRecorded(a, b *TVRecorded) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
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
