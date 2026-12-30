package server

// kagami-tv（TV につないだ端末で動くエージェント。apps/tv-agent）の配布と接続。
//
//   - 配布: server のイメージに入れたバイナリ（kagami-tv-<os>-<arch>）を配る。エージェントは自分の SHA-256 と
//     manifest を比べ、違えば取り直して入れ替える。server をデプロイすればエージェントも同じ版にそろう
//   - 導入: install.sh を端末で一度だけ流す（OS の依存、ユーザー、systemd のユニット、最初のバイナリ）
//   - 接続: エージェントは TV のトークン（Bearer）で /api/tv/agent/events につなぎ、TV の状態を受け取る。
//     TV がリモコンなどで消されたら /api/tv/agent/off で知らせる

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const defaultTVAgentDir = "/usr/local/share/kagami-tv"

//go:embed tv_agent_install.sh
var tvAgentInstallScript string

// 配るバイナリの名前（パスの外を読ませないよう、この形だけを通す）
var tvAgentFile = regexp.MustCompile(`^kagami-tv-linux-(arm64|amd64|arm)$`)

type tvAgentFileInfo struct {
	SHA256 string `json:"sha256"`
	Path   string `json:"path"`
}

// tvAgents は配るバイナリの SHA-256（読んだときの更新時刻ごとに覚えておく）
type tvAgents struct {
	dir   string
	mu    sync.Mutex
	cache map[string]struct {
		mod int64
		sha string
	}
}

// files は配れるバイナリ（キーは linux-arm64 など）
func (a *tvAgents) files() map[string]tvAgentFileInfo {
	out := map[string]tvAgentFileInfo{}
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !tvAgentFile.MatchString(e.Name()) {
			continue
		}
		sha, err := a.sha(e.Name())
		if err != nil {
			continue
		}
		out[strings.TrimPrefix(e.Name(), "kagami-tv-")] = tvAgentFileInfo{SHA256: sha, Path: "/api/tv/agent/" + e.Name()}
	}
	return out
}

func (a *tvAgents) sha(name string) (string, error) {
	path := filepath.Join(a.dir, name)
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if c, ok := a.cache[name]; ok && c.mod == st.ModTime().UnixNano() {
		return c.sha, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	sha := hex.EncodeToString(h.Sum(nil))
	if a.cache == nil {
		a.cache = map[string]struct {
			mod int64
			sha string
		}{}
	}
	a.cache[name] = struct {
		mod int64
		sha string
	}{st.ModTime().UnixNano(), sha}
	return sha, nil
}

// current はエージェントが名乗った SHA-256 が、配っているどれかと同じか。配るものがなければ古いとは言わない
func (a *tvAgents) current(sha string) bool {
	files := a.files()
	if len(files) == 0 {
		return true
	}
	for _, f := range files {
		if f.SHA256 == sha {
			return true
		}
	}
	return false
}

// tvAgentManifest は配っているバイナリと SHA-256。バイナリは公開しているコードなので、ログインは要らない
func (srv *Server) tvAgentManifest(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"files": srv.agents.files()})
}

func (srv *Server) tvAgentBinary(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !tvAgentFile.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepath.Join(srv.agents.dir, name))
}

// tvAgentInstall は端末で流す導入用のスクリプト。この server の URL を埋め込む
func (srv *Server) tvAgentInstall(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.WriteString(w, strings.ReplaceAll(tvAgentInstallScript, "@KAGAMI_URL@", requestOrigin(r)))
}

// isHTTPS はブラウザが HTTPS で開いているか（proxy の後ろなので X-Forwarded-Proto を見る）。
// HTTPS のときだけ Cookie に Secure を付ける（HTTP のままの構成ではログインできなくなるため）
func isHTTPS(r *http.Request) bool {
	return r.Header.Get("X-Forwarded-Proto") == "https" || r.TLS != nil
}

// requestOrigin はブラウザから見たこの server の URL
func requestOrigin(r *http.Request) string {
	if isHTTPS(r) {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

// tvAgentEvents はエージェント向け。自分の TV の状態を、変わるたびに送る。
// ?sha= で自分のバイナリの SHA-256 を名乗る（リモコンに更新待ちかを出す）
func (srv *Server) tvAgentEvents(w http.ResponseWriter, r *http.Request) {
	tv, ok := srv.currentTV(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "この TV は登録されていません")
		return
	}
	sha := r.URL.Query().Get("sha")
	if len(sha) > 64 {
		sha = sha[:64]
	}
	attach := func() (chan struct{}, func()) {
		ch := srv.tvs.subscribeAgent(tv.ID, sha)
		return ch, func() { srv.tvs.unsubscribeAgent(ch, tv.ID) }
	}
	srv.serveTVEvents(w, r, attach, srv.selfSnapshot(tv.ID))
}

// tvAgentOff は、エージェントが CEC で TV が消えたと知ったときに呼ぶ。再生を止めてチューナーを空ける
func (srv *Server) tvAgentOff(w http.ResponseWriter, r *http.Request) {
	tv, ok := srv.currentTV(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "この TV は登録されていません")
		return
	}
	if err := srv.turnOffTV(tv.ID, "TV が消された"); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
