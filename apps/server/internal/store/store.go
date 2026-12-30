// Package store は Kagami のユーザー、ログインセッション、予約とルールの作成者を JSON ファイルに保存する。
// 家庭内で使う規模なので、全部をメモリに持ち、変わるたびにファイルを書き直す。
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Role string

const (
	Admin  Role = "admin"
	Member Role = "user"
)

func (r Role) valid() bool { return r == Admin || r == Member }

const (
	// ログイン名と表示名の長さの上限（文字数）
	maxNameLen = 32
	// パスワードの長さの下限（バイト数）
	minPasswordLen = 8
)

type User struct {
	ID string `json:"id"`
	// Name はログインに使う名前。DisplayName は画面に出す名前で、空なら Name を出す
	Name         string    `json:"name"`
	DisplayName  string    `json:"displayName,omitempty"`
	Role         Role      `json:"role"`
	PasswordHash string    `json:"passwordHash"`
	CreatedAt    time.Time `json:"createdAt"`
	// Avatar はアップロードしたアイコンの形式と更新時刻。未設定なら空
	Avatar *Avatar `json:"avatar,omitempty"`
}

type Avatar struct {
	ContentType string `json:"contentType"`
	// Version は更新時刻（ミリ秒）。URL に付けてブラウザのキャッシュを切り替える
	Version int64 `json:"version"`
}

// Shown は画面に出す名前
func (u User) Shown() string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Name
}

type session struct {
	UserID    string    `json:"userId"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type data struct {
	Users []User `json:"users"`
	// キーはトークンの SHA-256。ファイルが漏れてもそのままログインには使えない
	Sessions map[string]session `json:"sessions"`
	// EPGStation の予約 ID・ルール ID → 作ったユーザーの ID
	ReserveOwners map[string]string `json:"reserveOwners"`
	RuleOwners    map[string]string `json:"ruleOwners"`
	// 最後にだれかが視聴したチャンネル。トップページで流すチャンネルの候補にする
	LastLiveChannel int64 `json:"lastLiveChannel,omitempty"`
	// 録画の容量の上限と、超えたときの動き
	StorageLimit StorageLimit `json:"storageLimit"`
	// 上限を超えたために止めた予約・消した録画（新しい順、最大 storageEventMax 件）
	StorageEvents []StorageEvent `json:"storageEvents,omitempty"`
	// 録画 ID → その録画を予約したユーザーの ID（録画中に予約と突き合わせて決める）
	RecordedOwners map[string]string `json:"recordedOwners,omitempty"`
	// 録画 ID → お気に入りにしたユーザーの ID
	Favorites map[string][]string `json:"favorites,omitempty"`
	// ユーザーの ID → 録画 ID → どこまで見たか（録画の先頭からの秒）
	Progress map[string]map[string]float64 `json:"progress,omitempty"`
	// 録画 ID → 保存用の mp4 にエンコードした記録
	Archives map[string]Archive `json:"archives,omitempty"`
	// ArchiveSince は、これより前に終わった録画は自動でエンコードしない時刻（Unix ミリ秒）。0 は全部エンコードする。
	// 保存用のエンコードを初めて動かしたときに決める
	ArchiveSince *int64 `json:"archiveSince,omitempty"`
	// 録画 ID → ゴミ箱に入れた記録
	Trash map[string]Trashed `json:"trash,omitempty"`
	// 録画をまとめるフォルダ
	Folders []Folder `json:"folders,omitempty"`
	// 録画 ID → 入っているフォルダの ID（空文字は手でフォルダから出した録画）
	RecordedFolders map[string]string `json:"recordedFolders,omitempty"`
	// ルール ID → そのルールの録画を入れるフォルダの指定
	RuleFolders map[string]RuleFolder `json:"ruleFolders,omitempty"`
	// ユーザーの ID → 視聴履歴（新しい順）
	History map[string][]HistoryEntry `json:"history,omitempty"`
	// 視聴履歴を残す日数（0 は無制限、未設定なら DefaultHistoryRetentionDays）
	HistoryRetentionDays *int `json:"historyRetentionDays,omitempty"`
	// H.264 の変換設定。未設定なら DefaultEncoding
	Encoding *Encoding `json:"encoding,omitempty"`
	// CM の検出の設定。未設定なら DefaultCMSettings
	CMSettings *CMSettings `json:"cmSettings,omitempty"`
	// 放送中の番組のサムネイルを集めるか（auto / on / off）。未設定なら DefaultLiveThumbnails
	LiveThumbnails string `json:"liveThumbnails,omitempty"`
	// 試験的な機能をアプリ全体で有効にするか（管理者が決める。既定はオフ）
	Experimental bool `json:"experimental,omitempty"`
	// ユーザーの ID → 表示の設定（項目 → 値）
	Preferences map[string]map[string]string `json:"preferences,omitempty"`
	// クリップの ID → クリップ
	Clips map[string]Clip `json:"clips,omitempty"`
	// テレビにつないだ視聴用の端末（登録した順）
	TVs []TV `json:"tvs,omitempty"`
	// 通知の購読と、もう知らせたことの記録
	Push push `json:"push,omitzero"`
}

var (
	ErrNotFound           = errors.New("ユーザーが見つかりません")
	ErrNameTaken          = errors.New("その名前はすでに使われています")
	ErrInvalidName        = fmt.Errorf("名前は 1〜%d 文字で、空白や記号の / は使えません", maxNameLen)
	ErrShortPassword      = fmt.Errorf("パスワードは %d 文字以上にしてください", minPasswordLen)
	ErrLastAdmin          = errors.New("管理者がいなくなるので、この操作はできません")
	ErrWrongPassword      = errors.New("ユーザー名かパスワードが違います")
	ErrAlreadySetup       = errors.New("初期設定は済んでいます")
	ErrInvalidDisplayName = fmt.Errorf("表示名は %d 文字までで、改行は使えません", maxNameLen)
)

type Store struct {
	path string
	now  func() time.Time

	mu sync.Mutex
	d  data
}

// Open はファイルを読む。なければ空で始める
func Open(path string) (*Store, error) {
	s := &Store{path: path, now: time.Now}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s.d); err != nil {
			return nil, fmt.Errorf("%s を読めません: %w", path, err)
		}
	}
	if s.d.Sessions == nil {
		s.d.Sessions = map[string]session{}
	}
	if s.d.ReserveOwners == nil {
		s.d.ReserveOwners = map[string]string{}
	}
	if s.d.RuleOwners == nil {
		s.d.RuleOwners = map[string]string{}
	}
	if s.d.RecordedOwners == nil {
		s.d.RecordedOwners = map[string]string{}
	}
	if s.d.Favorites == nil {
		s.d.Favorites = map[string][]string{}
	}
	if s.d.Progress == nil {
		s.d.Progress = map[string]map[string]float64{}
	}
	if s.d.Archives == nil {
		s.d.Archives = map[string]Archive{}
	}
	if s.d.Trash == nil {
		s.d.Trash = map[string]Trashed{}
	}
	if s.d.RecordedFolders == nil {
		s.d.RecordedFolders = map[string]string{}
	}
	if s.d.RuleFolders == nil {
		s.d.RuleFolders = map[string]RuleFolder{}
	}
	if s.d.History == nil {
		s.d.History = map[string][]HistoryEntry{}
	}
	if s.d.Clips == nil {
		s.d.Clips = map[string]Clip{}
	}
	return s, nil
}

// saveLocked は一時ファイルに書いてから置き換える（書き込み中に落ちても壊れないように）
func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.d, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func newID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func validName(name string) bool {
	n := utf8.RuneCountInString(name)
	return n >= 1 && n <= maxNameLen && strings.TrimSpace(name) == name && !strings.ContainsAny(name, "/\t\n\r")
}

// SetupRequired はユーザーがまだいないとき true。最初のユーザーは管理者になる
func (s *Store) SetupRequired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.d.Users) == 0
}

// Setup は最初の管理者を作る。すでにユーザーがいれば失敗する
func (s *Store) Setup(name, password string) (User, error) {
	return s.createUser(name, password, Admin, true)
}

func (s *Store) CreateUser(name, password string, role Role) (User, error) {
	return s.createUser(name, password, role, false)
}

func (s *Store) createUser(name, password string, role Role, setup bool) (User, error) {
	if !validName(name) {
		return User{}, ErrInvalidName
	}
	if len(password) < minPasswordLen {
		return User{}, ErrShortPassword
	}
	if !role.valid() {
		return User{}, fmt.Errorf("権限が正しくありません: %q", role)
	}
	// ハッシュは重いので、ロックの外で計算する
	hash, err := hashPassword(password)
	if err != nil {
		return User{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if setup && len(s.d.Users) > 0 {
		return User{}, ErrAlreadySetup
	}
	if s.findByNameLocked(name) != nil {
		return User{}, ErrNameTaken
	}
	u := User{ID: newID(8), Name: name, Role: role, PasswordHash: hash, CreatedAt: s.now()}
	s.d.Users = append(s.d.Users, u)
	return u, s.saveLocked()
}

func (s *Store) findByNameLocked(name string) *User {
	for i := range s.d.Users {
		if strings.EqualFold(s.d.Users[i].Name, name) {
			return &s.d.Users[i]
		}
	}
	return nil
}

func (s *Store) findLocked(id string) *User {
	for i := range s.d.Users {
		if s.d.Users[i].ID == id {
			return &s.d.Users[i]
		}
	}
	return nil
}

func (s *Store) Users() []User {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.d.Users)
}

// Authenticate は名前とパスワードを確かめる
func (s *Store) Authenticate(name, password string) (User, error) {
	s.mu.Lock()
	u := s.findByNameLocked(name)
	var found User
	if u != nil {
		found = *u
	}
	s.mu.Unlock()
	if u == nil {
		// ユーザーがいないときも同じだけ計算して、返事の速さで名前があるかを分からせない
		verifyPassword(dummyPasswordHash(), password)
		return User{}, ErrWrongPassword
	}
	if !verifyPassword(found.PasswordHash, password) {
		return User{}, ErrWrongPassword
	}
	return found, nil
}

// dummyPasswordHash は、いないユーザーのログインで照らし合わせる、だれのものでもないハッシュ
var dummyPasswordHash = sync.OnceValue(func() string {
	hash, _ := hashPassword(newID(16))
	return hash
})

func (s *Store) SetPassword(id, password string) error {
	if len(password) < minPasswordLen {
		return ErrShortPassword
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.findLocked(id)
	if u == nil {
		return ErrNotFound
	}
	u.PasswordHash = hash
	// パスワードを変えたら、ほかの端末のログインは切る
	s.deleteSessionsLocked(id)
	return s.saveLocked()
}

// deleteSessionsLocked はユーザーのセッションを全部消す（すべての端末でログアウトさせる）。通知の購読も消す
func (s *Store) deleteSessionsLocked(userID string) {
	for token, sess := range s.d.Sessions {
		if sess.UserID == userID {
			delete(s.d.Sessions, token)
		}
	}
	s.deletePushLocked(func(p PushSubscription) bool { return p.UserID == userID })
}

// SetPasswordByName はコマンドラインからのパスワードの再設定に使う
func (s *Store) SetPasswordByName(name, password string) error {
	// u は s.d.Users の要素を指すので、ロックを外す前に ID をコピーする（外したあとに Users が書き換わりうる）
	s.mu.Lock()
	var id string
	if u := s.findByNameLocked(name); u != nil {
		id = u.ID
	}
	s.mu.Unlock()
	if id == "" {
		return ErrNotFound
	}
	return s.SetPassword(id, password)
}

func (s *Store) adminCountLocked() int {
	n := 0
	for _, u := range s.d.Users {
		if u.Role == Admin {
			n++
		}
	}
	return n
}

// SetDisplayName は表示名を変える。空にするとログイン名を出す
func (s *Store) SetDisplayName(id, displayName string) error {
	displayName = strings.TrimSpace(displayName)
	if utf8.RuneCountInString(displayName) > maxNameLen || strings.ContainsAny(displayName, "\t\n\r") {
		return ErrInvalidDisplayName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.findLocked(id)
	if u == nil {
		return ErrNotFound
	}
	u.DisplayName = displayName
	return s.saveLocked()
}

// SetAvatar はアイコンの形式を記録する（画像は呼び出し側が保存する）。nil で未設定に戻す
func (s *Store) SetAvatar(id string, avatar *Avatar) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.findLocked(id)
	if u == nil {
		return ErrNotFound
	}
	u.Avatar = avatar
	return s.saveLocked()
}

func (s *Store) User(id string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.findLocked(id)
	if u == nil {
		return User{}, false
	}
	return *u, true
}

func (s *Store) SetRole(id string, role Role) error {
	if !role.valid() {
		return fmt.Errorf("権限が正しくありません: %q", role)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.findLocked(id)
	if u == nil {
		return ErrNotFound
	}
	if u.Role == Admin && role != Admin && s.adminCountLocked() == 1 {
		return ErrLastAdmin
	}
	u.Role = role
	return s.saveLocked()
}

func (s *Store) DeleteUser(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.findLocked(id)
	if u == nil {
		return ErrNotFound
	}
	if u.Role == Admin && s.adminCountLocked() == 1 {
		return ErrLastAdmin
	}
	s.d.Users = slices.DeleteFunc(s.d.Users, func(x User) bool { return x.ID == id })
	s.deleteSessionsLocked(id)
	// 視聴位置・視聴履歴とお気に入りはその人だけのものなので消す（予約した人の記録は「削除されたユーザー」として残す）
	delete(s.d.Progress, id)
	delete(s.d.History, id)
	delete(s.d.Preferences, id)
	for rec, users := range s.d.Favorites {
		s.setFavoriteUsersLocked(rec, slices.DeleteFunc(users, func(u string) bool { return u == id }))
	}
	for clipID, c := range s.d.Clips {
		if slices.Contains(c.Favorites, id) {
			c.Favorites = slices.DeleteFunc(slices.Clone(c.Favorites), func(u string) bool { return u == id })
			s.d.Clips[clipID] = c
		}
	}
	return s.saveLocked()
}

func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CreateSession はログインのトークンを発行する
func (s *Store) CreateSession(userID string, ttl time.Duration) (string, error) {
	token := newID(32)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for key, sess := range s.d.Sessions {
		if now.After(sess.ExpiresAt) {
			delete(s.d.Sessions, key)
		}
	}
	s.d.Sessions[tokenKey(token)] = session{UserID: userID, ExpiresAt: now.Add(ttl)}
	return token, s.saveLocked()
}

// SessionUser はトークンのユーザーを返す
func (s *Store) SessionUser(token string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.d.Sessions[tokenKey(token)]
	if !ok || s.now().After(sess.ExpiresAt) {
		return User{}, false
	}
	u := s.findLocked(sess.UserID)
	if u == nil {
		return User{}, false
	}
	return *u, true
}

func (s *Store) DeleteSession(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := tokenKey(token)
	delete(s.d.Sessions, key)
	s.deletePushLocked(func(p PushSubscription) bool { return p.Session == key })
	return s.saveLocked()
}

func (s *Store) SetReserveOwner(reserveID int64, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.ReserveOwners[strconv.FormatInt(reserveID, 10)] = userID
	return s.saveLocked()
}

// ReserveOwner は予約を入れたユーザーの ID。Kagami を通さずに入れた予約は false
func (s *Store) ReserveOwner(reserveID int64) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	owner, ok := s.d.ReserveOwners[strconv.FormatInt(reserveID, 10)]
	return owner, ok
}

func (s *Store) SetRuleOwner(ruleID int64, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.RuleOwners[strconv.FormatInt(ruleID, 10)] = userID
	return s.saveLocked()
}

func (s *Store) SetLastLiveChannel(channelID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.LastLiveChannel == channelID {
		return nil
	}
	s.d.LastLiveChannel = channelID
	return s.saveLocked()
}

func (s *Store) LastLiveChannel() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.LastLiveChannel
}

// Owners は予約とルールを作ったユーザーの ID。削除されたユーザーは空文字にする
type Owners struct {
	Reserves map[string]string `json:"reserves"`
	Rules    map[string]string `json:"rules"`
}

func (s *Store) Owners() Owners {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := func(owners map[string]string) map[string]string {
		out := make(map[string]string, len(owners))
		for id, userID := range owners {
			if s.findLocked(userID) == nil {
				userID = ""
			}
			out[id] = userID
		}
		return out
	}
	return Owners{Reserves: ids(s.d.ReserveOwners), Rules: ids(s.d.RuleOwners)}
}

// 録画の容量が上限を超えたときの動き
const (
	// LimitBlock は録画が始まる前に予約を止める（ルールの予約は除外、手動の予約は取り消す）
	LimitBlock = "block"
	// LimitRemove は保護されていない録画を古い順に消す
	LimitRemove = "remove"
	// LimitWarn は表示するだけ
	LimitWarn = "warn"
)

type StorageLimit struct {
	// 0 なら上限なし
	Bytes  int64  `json:"bytes"`
	Action string `json:"action"`
}

var ErrInvalidStorageLimit = errors.New("容量の上限と動作の指定が正しくありません")

func (l StorageLimit) normalized() StorageLimit {
	if l.Action == "" {
		l.Action = LimitBlock
	}
	return l
}

func (s *Store) StorageLimit() StorageLimit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.StorageLimit.normalized()
}

func (s *Store) SetStorageLimit(l StorageLimit) error {
	if l.Bytes < 0 || (l.Action != LimitBlock && l.Action != LimitRemove && l.Action != LimitWarn) {
		return ErrInvalidStorageLimit
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.StorageLimit = l
	return s.saveLocked()
}

const storageEventMax = 50

// StorageEvent の Kind
const (
	// StorageEventSkipped はルールの予約を除外した
	StorageEventSkipped = "skipped"
	// StorageEventCanceled は手動の予約を取り消した
	StorageEventCanceled = "canceled"
	// StorageEventRemoved は録画を消した
	StorageEventRemoved = "removed"
)

// StorageEvent は上限のために止めた予約か消した録画
type StorageEvent struct {
	At int64 `json:"at"`
	// StorageEventSkipped / StorageEventCanceled / StorageEventRemoved
	Kind string `json:"kind"`
	Name string `json:"name"`
}

func (s *Store) AddStorageEvent(e StorageEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.StorageEvents = append([]StorageEvent{e}, s.d.StorageEvents...)
	if len(s.d.StorageEvents) > storageEventMax {
		s.d.StorageEvents = s.d.StorageEvents[:storageEventMax]
	}
	return s.saveLocked()
}

func (s *Store) StorageEvents() []StorageEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]StorageEvent{}, s.d.StorageEvents...)
}
