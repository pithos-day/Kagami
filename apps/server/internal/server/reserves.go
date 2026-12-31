package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// 予約の作成と取り消しを EPGStation に送る前の確かめ

const (
	// 時刻を指定した予約の名前（文字数）と長さの上限。画面（lib/timeReserve.ts）と同じ
	timeReserveNameMax = 200
	timeReserveMax     = 24 * time.Hour
	reserveBodyMax     = 64 << 10
)

// newReserve は POST /api/reserves で EPGStation に送る項目。ここにないもの（保存先やエンコードの指定）は送らない。
// EPGStation は saveOption.directory の「..」を除かないので、そのまま送ると録画のフォルダの外に書ける
type newReserve struct {
	ProgramID    *int64       `json:"programId,omitempty"`
	Time         *reserveTime `json:"timeSpecifiedOption,omitempty"`
	AllowEndLack *bool        `json:"allowEndLack,omitempty"`
}

type reserveTime struct {
	Name      string `json:"name"`
	ChannelID int64  `json:"channelId"`
	StartAt   int64  `json:"startAt"`
	EndAt     int64  `json:"endAt"`
}

// checkNewReserve は POST /api/reserves の中身を確かめ、断る理由を返す（空なら通す）。
// 通すときは、確かめた項目だけで r の中身を作り直す（キーの大文字と小文字の違いや重複で、確かめたものと違う値を送らない）。
// EPGStation は、終わりが始まりより前の時刻指定も受け付けて、何も録画しない予約を作る
func checkNewReserve(r *http.Request, now time.Time) (string, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, reserveBodyMax+1))
	if err != nil {
		return "", err
	}
	if len(body) > reserveBodyMax {
		return "予約の指定が大きすぎます", nil
	}
	var v newReserve
	if json.Unmarshal(body, &v) != nil || (v.ProgramID == nil) == (v.Time == nil) {
		return "番組か時刻のどちらかを指定してください", nil
	}
	if v.Time != nil {
		if reason := v.Time.check(now); reason != "" {
			return reason, nil
		}
	}
	checked, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	r.Body = io.NopCloser(bytes.NewReader(checked))
	r.ContentLength = int64(len(checked))
	return "", nil
}

// check は時刻の指定を断る理由を返す（空なら通す）
func (t reserveTime) check(now time.Time) string {
	name := strings.TrimSpace(t.Name)
	switch {
	case name == "" || utf8.RuneCountInString(name) > timeReserveNameMax || strings.ContainsAny(name, "\t\r\n"):
		return fmt.Sprintf("予約の名前は 1〜%d 文字で、改行は使えません", timeReserveNameMax)
	case t.ChannelID <= 0:
		return "チャンネルを選んでください"
	case t.EndAt <= t.StartAt:
		return "終わりの時刻は、始まりより後にしてください"
	case t.EndAt <= now.UnixMilli():
		return "もう過ぎた時間は予約できません"
	case t.EndAt-t.StartAt > timeReserveMax.Milliseconds():
		return "予約の長さは 24 時間までにしてください"
	}
	return ""
}

var (
	reservePath     = regexp.MustCompile(`^/api/reserves/(\d+)$`)
	reserveSkipPath = regexp.MustCompile(`^/api/reserves/(\d+)/skip$`)
)

func reservePathID(p string) (int64, bool) { return pathID(reservePath, p) }

// pathID は re の 1 つ目のかっこに合う ID を p から読む
func pathID(re *regexp.Regexp, p string) (int64, bool) {
	m := re.FindStringSubmatch(p)
	if m == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	return id, err == nil
}

// checkCancelReserve は user が予約を取り消せるかを確かめ、断るときの状態コードと理由を返す（0 なら通す）。
// 一般ユーザーが取り消せるのは、自分で入れた手動の予約だけ
func (srv *Server) checkCancelReserve(ctx context.Context, id int64, user store.User) (int, string) {
	if user.Role == store.Admin {
		return 0, ""
	}
	const denied = "取り消せるのは、自分で入れた予約だけです"
	if owner, ok := srv.store.ReserveOwner(id); !ok || owner != user.ID {
		return http.StatusForbidden, denied
	}
	// 記録は ID だけなので、EPGStation のデータを作り直して ID が使い回されたときに、ルールの予約を除外しないよう確かめる
	var reserve reserveSlot
	if err := srv.getJSON(ctx, srv.cfg.EPGStationURL.JoinPath("/api/reserves", strconv.FormatInt(id, 10)), &reserve); err != nil {
		return http.StatusBadGateway, "EPGStation から予約を読めません"
	}
	if reserve.RuleID != nil {
		return http.StatusForbidden, denied
	}
	return 0, ""
}
