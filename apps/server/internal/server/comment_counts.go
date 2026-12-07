package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 録画の一覧に出す、保存したコメントの数。
// ファイルは数 MB になることがあるので、数えた結果をファイルの更新時刻と大きさで覚えておき、変わったときだけ数え直す

type commentCountCache struct {
	mu     sync.Mutex
	counts map[string]commentCount
}

type commentCount struct {
	modTime time.Time
	size    int64
	count   int
}

// commentCounts は録画 ID → 保存したコメントの数。コメントが 0 件の録画と、まだ保存していない録画は入らない
func (srv *Server) commentCounts() map[string]int {
	out := map[string]int{}
	if srv.cfg.CommentsDir == "" {
		return out
	}
	entries, err := os.ReadDir(srv.cfg.CommentsDir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			srv.cfg.Logger.Warn("コメントのフォルダを読めません", "err", err)
		}
		return out
	}
	c := &srv.commentCountCache
	c.mu.Lock()
	defer c.mu.Unlock()
	seen := map[string]commentCount{}
	for _, e := range entries {
		// <録画 ID>.json だけ（<録画 ID>.pending.json はまだ保存していない）
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		if _, err := strconv.ParseInt(id, 10, 64); err != nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		cached, ok := c.counts[id]
		if !ok || !cached.modTime.Equal(info.ModTime()) || cached.size != info.Size() {
			n, err := countSavedComments(filepath.Join(srv.cfg.CommentsDir, e.Name()))
			if err != nil {
				srv.cfg.Logger.Warn("保存したコメントを数えられません", "recordedId", id, "err", err)
				continue
			}
			cached = commentCount{modTime: info.ModTime(), size: info.Size(), count: n}
		}
		seen[id] = cached
		if cached.count > 0 {
			out[id] = cached.count
		}
	}
	// 消えたファイルの分は忘れる
	c.counts = seen
	return out
}

func countSavedComments(name string) (int, error) {
	f, err := os.Open(name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	// 中身は要らないので、空の構造体で読んで数だけ取る
	var saved struct {
		Comments []struct{} `json:"comments"`
	}
	if err := json.NewDecoder(f).Decode(&saved); err != nil {
		return 0, err
	}
	return len(saved.Comments), nil
}
