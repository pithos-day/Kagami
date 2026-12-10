package main

// server が配っている kagami-tv と自分を比べ、違えば取り直して入れ替える。入れ替えたら終了し、systemd に起動し直してもらう

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// errUpdated は自分を入れ替えたので終了して起動し直す
var errUpdated = errors.New("kagami-tv を更新しました。起動し直します")

type manifest struct {
	Files map[string]struct {
		SHA256 string `json:"sha256"`
		Path   string `json:"path"`
	} `json:"files"`
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type updater struct {
	k   *kagami
	exe string
	sha string
	log func(msg string, args ...any)
}

// check は server のものと違えば入れ替えて errUpdated を返す。配っていなければ何もしない
func (u *updater) check(ctx context.Context) error {
	var m manifest
	if err := getJSON(ctx, u.k.client, u.k.base+"/api/tv/agent/manifest", &m); err != nil {
		return err
	}
	f, ok := m.Files[runtime.GOOS+"-"+runtime.GOARCH]
	if !ok || f.SHA256 == "" || f.SHA256 == u.sha {
		return nil
	}
	u.log("新しい kagami-tv があります", "current", short(u.sha), "new", short(f.SHA256))
	if err := u.replace(ctx, f.Path, f.SHA256); err != nil {
		return fmt.Errorf("kagami-tv を更新できません: %w", err)
	}
	return errUpdated
}

func (u *updater) replace(ctx context.Context, path, want string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.k.base+path, nil)
	if err != nil {
		return err
	}
	res, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("取ってこられません: %s", res.Status)
	}
	next := u.exe + ".new"
	f, err := os.OpenFile(next, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(res.Body, 256<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(next)
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(next)
		return fmt.Errorf("SHA-256 が合いません（%s のはずが %s）", short(want), short(got))
	}
	// 新しいものが動くことを確かめてから入れ替える（動かなければ今のまま）
	vctx, vcancel := context.WithTimeout(ctx, 10*time.Second)
	defer vcancel()
	if out, err := exec.CommandContext(vctx, next, "version").CombinedOutput(); err != nil {
		os.Remove(next)
		return fmt.Errorf("新しい kagami-tv が動きません: %v %s", err, out)
	}
	// 前のものは .prev に残す（手で戻せるように）
	_ = os.Remove(u.exe + ".prev")
	if err := os.Link(u.exe, u.exe+".prev"); err != nil {
		u.log("前の kagami-tv を残せません", "err", err)
	}
	return os.Rename(next, u.exe)
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
