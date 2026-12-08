package cmsignal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pithos-day/kagami/apps/transcoder/internal/atomicfile"
)

// 録画の手がかりをディスクに残す（再起動しても解析し直さない。録画 1 本で数十〜百 KB）

const (
	// signalsCacheVersion は残した手がかりの形。解析の仕方を変えたら上げる（前の版のものは解析し直す）
	signalsCacheVersion = 1
	// signalsCacheKeep は残す録画の数。超えたら古いものから消す
	signalsCacheKeep = 1000
)

// cachedSignals は録画 1 本の手がかり
type cachedSignals struct {
	Version int `json:"version"`
	// ChannelID は録画のチャンネル（チャンネルを知らずに読むときに、ウォーターマークの型を選ぶ）
	ChannelID int64 `json:"channelId"`
	// Watermark は解析に使った局のウォーターマークの型の名前（なければ空）。型が変わったら解析し直す
	Watermark string  `json:"watermark"`
	Signals   Signals `json:"signals"`
}

// UseCache は解析した手がかりを dir に残す（空なら残さない）
func (r *Recorded) UseCache(dir string) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	r.cacheDir = dir
	return nil
}

func (r *Recorded) cachePath(videoFileID int64) string {
	return filepath.Join(r.cacheDir, strconv.FormatInt(videoFileID, 10)+".json")
}

func templateName(t *WatermarkTemplate) string {
	if t == nil {
		return ""
	}
	return t.Name
}

// loadCached は残した手がかり。ない・古い形・ウォーターマークの型が変わったなら false。
// channelID が 0 なら、残したときのチャンネルで型を選ぶ
func (r *Recorded) loadCached(videoFileID, channelID int64) (Signals, bool) {
	if r.cacheDir == "" {
		return Signals{}, false
	}
	b, err := os.ReadFile(r.cachePath(videoFileID))
	if err != nil {
		return Signals{}, false
	}
	var c cachedSignals
	if json.Unmarshal(b, &c) != nil || c.Version != signalsCacheVersion {
		return Signals{}, false
	}
	if channelID <= 0 {
		channelID = c.ChannelID
	}
	if c.Watermark != templateName(r.watermarks.Template(channelID)) {
		return Signals{}, false
	}
	return c.Signals, true
}

// saveCached は手がかりを残し、残す数を超えたら古いものから消す。残せなくても解析の結果は使う
func (r *Recorded) saveCached(videoFileID, channelID int64, watermark *WatermarkTemplate, s Signals) {
	if r.cacheDir == "" {
		return
	}
	b, err := json.Marshal(cachedSignals{Version: signalsCacheVersion, ChannelID: channelID, Watermark: templateName(watermark), Signals: s})
	if err == nil {
		err = atomicfile.Write(r.cachePath(videoFileID), b)
	}
	if err != nil {
		r.logger.Warn("CM の手がかりを残せません", "videoFileId", videoFileID, "err", err)
		return
	}
	r.pruneCache()
}

// pruneCache は残す数を超えた分を、古く書いたものから消す
func (r *Recorded) pruneCache() {
	entries, err := os.ReadDir(r.cacheDir)
	if err != nil {
		return
	}
	type file struct {
		name string
		at   int64
	}
	var files []file
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, file{e.Name(), info.ModTime().UnixNano()})
		}
	}
	if len(files) <= signalsCacheKeep {
		return
	}
	slices.SortFunc(files, func(a, b file) int { return int(a.at - b.at) })
	for _, f := range files[:len(files)-signalsCacheKeep] {
		_ = os.Remove(filepath.Join(r.cacheDir, f.name))
	}
}
