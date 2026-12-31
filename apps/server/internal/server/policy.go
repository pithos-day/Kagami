package server

import (
	"net/http"
	"regexp"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// epgRule は EPGStation の API のうち、Kagami から通してよいもの。ここにないものは全部断る。
// 方針: 見ることと予約すること、自分の予約を取り消すことは誰でもできる。ほかの削除とルールの操作は管理者だけ。
type epgRule struct {
	method string
	path   *regexp.Regexp
	role   store.Role
}

func rule(method, pattern string, role store.Role) epgRule {
	return epgRule{method: method, path: regexp.MustCompile(`^/api` + pattern + `$`), role: role}
}

// id は int64 に収まる桁数まで。読めない ID が、ID で確かめる処理（checkCancelReserve やゴミ箱）を通らずに転送されないようにする
const id = `/\d{1,18}`

var epgRules = []epgRule{
	// 見る
	rule(http.MethodGet, `/channels`, store.Member),
	rule(http.MethodGet, `/channels`+id+`/logo`, store.Member),
	rule(http.MethodGet, `/config`, store.Member),
	rule(http.MethodGet, `/schedules`, store.Member),
	rule(http.MethodGet, `/schedules/broadcasting`, store.Member),
	rule(http.MethodPost, `/schedules/search`, store.Member), // 検索は POST だが読むだけ
	rule(http.MethodGet, `/reserves`, store.Member),
	rule(http.MethodGet, `/reserves/lists`, store.Member),
	rule(http.MethodGet, `/recorded`, store.Member),
	rule(http.MethodGet, `/recorded`+id, store.Member),
	rule(http.MethodGet, `/recording`, store.Member),
	rule(http.MethodGet, `/storages`, store.Member),
	rule(http.MethodGet, `/thumbnails`+id, store.Member),
	rule(http.MethodGet, `/videos`+id, store.Member),
	rule(http.MethodGet, `/videos`+id+`/duration`, store.Member),

	// 予約する
	rule(http.MethodPost, `/reserves`, store.Member),

	// 録画を自動削除から守るのは管理者だけ（守った録画は容量の上限でも消えない）
	rule(http.MethodPut, `/recorded`+id+`/protect`, store.Admin),
	rule(http.MethodPut, `/recorded`+id+`/unprotect`, store.Admin),

	// 予約の取り消し。一般ユーザーは自分で入れた手動の予約だけ（checkCancelReserve で確かめる）
	rule(http.MethodDelete, `/reserves`+id, store.Member),

	// ルールの予約の除外と重複の解除、録画の削除は管理者だけ
	rule(http.MethodDelete, `/reserves`+id+`/skip`, store.Admin),
	rule(http.MethodDelete, `/reserves`+id+`/overlap`, store.Admin),
	rule(http.MethodDelete, `/recorded`+id, store.Admin),

	// ルールは管理者だけ（一覧を見ることも含む）
	rule(http.MethodGet, `/rules`, store.Admin),
	rule(http.MethodGet, `/rules`+id, store.Admin),
	rule(http.MethodPost, `/rules`, store.Admin),
	rule(http.MethodPut, `/rules`+id, store.Admin),
	rule(http.MethodPut, `/rules`+id+`/enable`, store.Admin),
	rule(http.MethodPut, `/rules`+id+`/disable`, store.Admin),
	rule(http.MethodDelete, `/rules`+id, store.Admin),
}

// epgAccess は path（EPGStation 側の /api/...）を user が使えるかを返す。
// found は API が許可リストにあるか（なければ 404 にする）
func epgAccess(method, path string, user store.User) (allowed, found bool) {
	for _, r := range epgRules {
		if r.method == method && r.path.MatchString(path) {
			return r.role == store.Member || user.Role == store.Admin, true
		}
	}
	return false, false
}
