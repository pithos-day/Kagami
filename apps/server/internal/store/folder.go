package store

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// フォルダの名前の長さの上限（文字数）
const MaxFolderNameLen = 64

var (
	ErrFolderNotFound    = errors.New("フォルダが見つかりません")
	ErrFolderNameTaken   = errors.New("同じ名前のフォルダがあります")
	ErrInvalidFolderName = fmt.Errorf("フォルダの名前は 1〜%d 文字で、改行は使えません", MaxFolderNameLen)
)

// Folder は録画をまとめるフォルダ。入れ子にはしない
type Folder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// 作った時刻（Unix ミリ秒）
	CreatedAt int64 `json:"createdAt"`
}

// RuleFolder はルールの録画を入れるフォルダの指定。Name が空ならルールのキーワードを名前にする
type RuleFolder struct {
	Name string `json:"name"`
	// FolderID は最初に入れたフォルダ。あとでフォルダの名前を変えても、同じフォルダに入れ続ける
	FolderID string `json:"folderId,omitempty"`
}

// NormalizeFolderName は前後の空白を除いた名前を返す。使えない名前なら ErrInvalidFolderName
func NormalizeFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n < 1 || n > MaxFolderNameLen || strings.ContainsAny(name, "\t\n\r") {
		return "", ErrInvalidFolderName
	}
	return name, nil
}

func (s *Store) findFolderLocked(id string) *Folder {
	for i := range s.d.Folders {
		if s.d.Folders[i].ID == id {
			return &s.d.Folders[i]
		}
	}
	return nil
}

func (s *Store) findFolderByNameLocked(name string) *Folder {
	for i := range s.d.Folders {
		if strings.EqualFold(s.d.Folders[i].Name, name) {
			return &s.d.Folders[i]
		}
	}
	return nil
}

// Folders はフォルダの一覧（名前の順）
func (s *Store) Folders() []Folder {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Folder{}, s.d.Folders...)
	slices.SortFunc(out, func(a, b Folder) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// CreateFolder はフォルダを作る。同じ名前（大文字と小文字は区別しない）があれば ErrFolderNameTaken
func (s *Store) CreateFolder(name string) (Folder, error) {
	name, err := NormalizeFolderName(name)
	if err != nil {
		return Folder{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.findFolderByNameLocked(name) != nil {
		return Folder{}, ErrFolderNameTaken
	}
	f := s.addFolderLocked(name)
	return f, s.saveLocked()
}

func (s *Store) addFolderLocked(name string) Folder {
	f := Folder{ID: newID(8), Name: name, CreatedAt: s.now().UnixMilli()}
	s.d.Folders = append(s.d.Folders, f)
	return f
}

// RenameFolder はフォルダの名前を変える
func (s *Store) RenameFolder(id, name string) (Folder, error) {
	name, err := NormalizeFolderName(name)
	if err != nil {
		return Folder{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.findFolderLocked(id)
	if f == nil {
		return Folder{}, ErrFolderNotFound
	}
	if other := s.findFolderByNameLocked(name); other != nil && other.ID != id {
		return Folder{}, ErrFolderNameTaken
	}
	f.Name = name
	return *f, s.saveLocked()
}

// DeleteFolder はフォルダを消す。中の録画は消さず、どのフォルダにも入っていない状態に戻す。
// 戻した録画は、手でフォルダから出したものと同じく、ルールの指定で入れ直さない
func (s *Store) DeleteFolder(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.findFolderLocked(id) == nil {
		return ErrFolderNotFound
	}
	s.d.Folders = slices.DeleteFunc(s.d.Folders, func(f Folder) bool { return f.ID == id })
	for rec, folder := range s.d.RecordedFolders {
		if folder == id {
			s.d.RecordedFolders[rec] = ""
		}
	}
	return s.saveLocked()
}

// SetRecordedFolder は録画を入れるフォルダを決める。folderID が空ならフォルダから出す。
// 出した録画はルールの指定で入れ直さない（空の値を残して覚えておく）
func (s *Store) SetRecordedFolder(recordedID int64, folderID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if folderID != "" && s.findFolderLocked(folderID) == nil {
		return ErrFolderNotFound
	}
	s.d.RecordedFolders[recKey(recordedID)] = folderID
	return s.saveLocked()
}

// HasRecordedFolder はフォルダを決めた（または手で出した）録画なら true
func (s *Store) HasRecordedFolder(recordedID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.d.RecordedFolders[recKey(recordedID)]
	return ok
}

// RuleFolderLinked はルールの録画を入れるフォルダがもう決まっていて、まだあれば true（名前を調べなくてよい）
func (s *Store) RuleFolderLinked(ruleID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rf, ok := s.d.RuleFolders[strconv.FormatInt(ruleID, 10)]
	return ok && rf.FolderID != "" && s.findFolderLocked(rf.FolderID) != nil
}

// FileRecordedByRule はルールの指定で録画をフォルダに入れる。ルールのフォルダが決まっていればそこに入れ、
// なければ folderName のフォルダ（なければ作る）に入れて、ルールのフォルダとして覚える。
// フォルダが決まっている（手で出したものを含む）録画と、指定のないルールの録画は変えない
func (s *Store) FileRecordedByRule(recordedID, ruleID int64, folderName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := recKey(recordedID)
	if _, ok := s.d.RecordedFolders[key]; ok {
		return nil
	}
	ruleKey := strconv.FormatInt(ruleID, 10)
	rf, ok := s.d.RuleFolders[ruleKey]
	if !ok {
		return nil
	}
	f := s.findFolderLocked(rf.FolderID)
	if f == nil || rf.FolderID == "" {
		name, err := NormalizeFolderName(folderName)
		if err != nil {
			return err
		}
		if f = s.findFolderByNameLocked(name); f == nil {
			created := s.addFolderLocked(name)
			f = &created
		}
		rf.FolderID = f.ID
		s.d.RuleFolders[ruleKey] = rf
	}
	s.d.RecordedFolders[key] = f.ID
	return s.saveLocked()
}

// RecordedFolders は録画 ID → フォルダ ID（フォルダに入っている録画だけ）
func (s *Store) RecordedFolders() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.d.RecordedFolders))
	for rec, folder := range s.d.RecordedFolders {
		if folder != "" {
			out[rec] = folder
		}
	}
	return out
}

// RuleFolders はルール ID → 録画を入れるフォルダの指定
func (s *Store) RuleFolders() map[string]RuleFolder {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]RuleFolder, len(s.d.RuleFolders))
	for id, f := range s.d.RuleFolders {
		out[id] = f
	}
	return out
}

// SetRuleFolder はルールの録画を入れるフォルダを指定する。nil なら指定を外す
func (s *Store) SetRuleFolder(ruleID int64, f *RuleFolder) error {
	key := strconv.FormatInt(ruleID, 10)
	s.mu.Lock()
	defer s.mu.Unlock()
	if f == nil {
		if _, ok := s.d.RuleFolders[key]; !ok {
			return nil
		}
		delete(s.d.RuleFolders, key)
		return s.saveLocked()
	}
	rf := RuleFolder{Name: strings.TrimSpace(f.Name)}
	if rf.Name != "" {
		name, err := NormalizeFolderName(rf.Name)
		if err != nil {
			return err
		}
		rf.Name = name
	}
	// 名前の指定が同じなら、決まっているフォルダ（あとで名前を変えたものを含む）をそのまま使う
	if prev, ok := s.d.RuleFolders[key]; ok && prev.Name == rf.Name {
		rf.FolderID = prev.FolderID
	}
	s.d.RuleFolders[key] = rf
	return s.saveLocked()
}
