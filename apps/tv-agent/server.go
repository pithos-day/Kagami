package main

// Kagami の server とのやり取り（TV のトークンを Bearer で送る）

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 視聴用ページが使う Cookie の名前（server の tvCookieName と同じ）
const tvCookieName = "kagami_tv"

var errUnauthorized = errors.New("この TV は登録されていません")

// tvState は server が送る TV の状態のうち、エージェントが使うもの
type tvState struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Power bool   `json:"power"`
	// Connected は視聴用ページが server につながっているか
	Connected bool `json:"connected"`
}

type kagami struct {
	base   string
	client *http.Client
}

func newKagami(base string) *kagami {
	return &kagami{base: base, client: &http.Client{Timeout: 30 * time.Second}}
}

func (k *kagami) request(ctx context.Context, path, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.base+path, nil)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := k.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusUnauthorized {
		res.Body.Close()
		return nil, errUnauthorized
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s: %s", path, res.Status)
	}
	return res, nil
}

func getJSON(ctx context.Context, client *http.Client, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", u, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(v)
}

// self はトークンが有効か確かめる。登録が消されていれば errUnauthorized
func (k *kagami) self(ctx context.Context, token string) (tvState, error) {
	var tv tvState
	res, err := k.request(ctx, "/api/tv/self", token)
	if err != nil {
		return tv, err
	}
	defer res.Body.Close()
	return tv, json.NewDecoder(res.Body).Decode(&tv)
}

// turnedOff は、TV が消えたので Kagami もオフにするよう server に頼む
func (k *kagami) turnedOff(ctx context.Context, token string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.base+"/api/tv/agent/off", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := k.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusUnauthorized:
		return errUnauthorized
	}
	return fmt.Errorf("/api/tv/agent/off: %s", res.Status)
}

// appName は TV（CEC）に出す名前の元。server でアプリ名を上書きしていればそれを使う
func (k *kagami) appName(ctx context.Context) (string, error) {
	var b struct {
		Name string `json:"name"`
	}
	err := getJSON(ctx, k.client, k.base+"/api/kagami/branding", &b)
	return b.Name, err
}

// pageVersion は視聴用ページの版。画面のファイル名にはビルドごとのハッシュが入るので、index.html が変われば新しい版
func (k *kagami) pageVersion(ctx context.Context) (string, error) {
	res, err := k.request(ctx, "/tv", "")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(res.Body, 1<<20)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// events は TV の状態を SSE で受け取り、届くたびに onState を呼ぶ。切れたら返る
func (k *kagami) events(ctx context.Context, token, sha string, onState func(tvState)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		k.base+"/api/tv/agent/events?sha="+url.QueryEscape(sha), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")
	// SSE は長くつなぐので、全体の時間切れは付けない
	res, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return errUnauthorized
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("TV の状態を受け取れません: %s", res.Status)
	}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var tv tvState
		if json.Unmarshal([]byte(data), &tv) == nil {
			onState(tv)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return io.EOF
}
