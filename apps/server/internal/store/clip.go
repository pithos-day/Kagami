package store

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// クリップ。ライブで見た区間か録画から切り出した短い mp4 で、作った人のほかのユーザーも見られる。
// mp4 と縮小画像とコメントは server のデータの下に置き（server.Config.ClipsDir）、ここには情報だけを残す

// ClipState はクリップの状態
type ClipState string

const (
	ClipEncoding ClipState = "encoding"
	ClipReady    ClipState = "ready"
	ClipFailed   ClipState = "failed"
)

// MaxClipTitleLen はクリップのタイトルの長さの上限（文字数）
const MaxClipTitleLen = 100

var (
	ErrClipNotFound = errors.New("クリップがありません")
	ErrClipTitle    = fmt.Errorf("タイトルは 1〜%d 文字で、改行は使えません", MaxClipTitleLen)
)

type Clip struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Owner は作ったユーザーの ID
	Owner     string    `json:"owner"`
	CreatedAt int64     `json:"createdAt"`
	State     ClipState `json:"state"`
	Error     string    `json:"error,omitempty"`
	// Source は live（ライブで見た区間）か recorded（録画）。録画なら RecordedID
	Source     string `json:"source"`
	RecordedID int64  `json:"recordedId,omitempty"`
	ChannelID  int64  `json:"channelId"`
	// ProgramName は切り出したときの番組名
	ProgramName string `json:"programName"`
	// StartAt・EndAt は切り出した区間の放送時刻（Unix ミリ秒）。コメントを合わせるのに使う
	StartAt int64 `json:"startAt"`
	EndAt   int64 `json:"endAt"`
	// Duration は mp4 の長さ（秒）、Size は mp4 の大きさ（バイト）。できてから入る
	Duration float64 `json:"duration,omitempty"`
	Size     int64   `json:"size,omitempty"`
	// Comments は保存した実況コメントの数
	Comments int `json:"comments,omitempty"`
	// Favorites はお気に入りにしたユーザーの ID
	Favorites []string `json:"favorites,omitempty"`
	// TrashedAt はゴミ箱に入れた時刻（Unix ミリ秒、入れていなければ 0）と、入れたユーザー
	TrashedAt int64  `json:"trashedAt,omitempty"`
	TrashedBy string `json:"trashedBy,omitempty"`
}

// ValidClipTitle はタイトルの前後の空白を落とし、使えるかを確かめる
func ValidClipTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if n := utf8.RuneCountInString(title); n == 0 || n > MaxClipTitleLen || strings.ContainsAny(title, "\r\n") {
		return "", ErrClipTitle
	}
	return title, nil
}

// AddClip はクリップを足す
func (s *Store) AddClip(c Clip) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.Clips == nil {
		s.d.Clips = map[string]Clip{}
	}
	s.d.Clips[c.ID] = c
	return s.saveLocked()
}

// Clip は id のクリップ（ゴミ箱のものも含む）
func (s *Store) Clip(id string) (Clip, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.d.Clips[id]
	if ok {
		c.Favorites = slices.Clone(c.Favorites)
	}
	return c, ok
}

// Clips は全部のクリップ（ゴミ箱のものも含む）を、作った新しい順に返す
func (s *Store) Clips() []Clip {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Clip, 0, len(s.d.Clips))
	for _, c := range s.d.Clips {
		c.Favorites = slices.Clone(c.Favorites)
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Clip) int { return cmp.Or(cmp.Compare(b.CreatedAt, a.CreatedAt), cmp.Compare(a.ID, b.ID)) })
	return out
}

// UpdateClip は id のクリップを update で書き換える
func (s *Store) UpdateClip(id string, update func(*Clip)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.d.Clips[id]
	if !ok {
		return ErrClipNotFound
	}
	update(&c)
	s.d.Clips[id] = c
	return s.saveLocked()
}

// DeleteClip はクリップの記録を消す
func (s *Store) DeleteClip(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.d.Clips[id]; !ok {
		return ErrClipNotFound
	}
	delete(s.d.Clips, id)
	return s.saveLocked()
}

// SetClipFavorite はクリップをお気に入りにする（on が false なら外す）
func (s *Store) SetClipFavorite(id, userID string, on bool) error {
	return s.UpdateClip(id, func(c *Clip) {
		has := slices.Contains(c.Favorites, userID)
		switch {
		case on && !has:
			c.Favorites = append(c.Favorites, userID)
		case !on && has:
			c.Favorites = slices.DeleteFunc(c.Favorites, func(u string) bool { return u == userID })
		}
	})
}

// FailUnfinishedClips は作っている途中のクリップを失敗にする（server を起動したとき。前回の作業は続かない）。
// 失敗にした数を返す
func (s *Store) FailUnfinishedClips(reason string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, c := range s.d.Clips {
		if c.State == ClipEncoding {
			c.State, c.Error = ClipFailed, reason
			s.d.Clips[id] = c
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}

// NewClipID はクリップの ID（16 桁の 16 進数）
func NewClipID() string { return newID(8) }
