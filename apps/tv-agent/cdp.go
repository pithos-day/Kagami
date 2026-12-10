package main

// Chromium の DevTools Protocol。視聴用ページのタブ 1 つにつなぎ、Cookie の出し入れ、移動、
// 読み込み直し、生きているかの確認に使う

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type cdpResult struct {
	result json.RawMessage
	err    error
}

type cdp struct {
	ws      *wsConn
	mu      sync.Mutex
	nextID  int
	pending map[int]chan cdpResult
	done    chan struct{}
	err     error
}

type cdpTarget struct {
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

// dialPage はデバッグ用のポートで開いているページのタブにつなぐ。タブがなければ作る
func dialPage(ctx context.Context, port int) (*cdp, error) {
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	var targets []cdpTarget
	if err := getJSON(ctx, http.DefaultClient, base+"/json/list", &targets); err != nil {
		return nil, err
	}
	var wsURL string
	for _, t := range targets {
		if t.Type == "page" {
			wsURL = t.WebSocketDebuggerURL
			break
		}
	}
	if wsURL == "" {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPut, base+"/json/new?about:blank", nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		var t cdpTarget
		err = json.NewDecoder(res.Body).Decode(&t)
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		wsURL = t.WebSocketDebuggerURL
	}
	if !isWSURL(wsURL) {
		return nil, fmt.Errorf("ページにつなげません: %q", wsURL)
	}
	ws, err := wsDial(wsURL, 10*time.Second)
	if err != nil {
		return nil, err
	}
	c := &cdp{ws: ws, pending: map[int]chan cdpResult{}, done: make(chan struct{})}
	go c.read()
	return c, nil
}

func (c *cdp) read() {
	defer close(c.done)
	for {
		b, err := c.ws.ReadMessage()
		if err != nil {
			c.mu.Lock()
			c.err = err
			for id, ch := range c.pending {
				ch <- cdpResult{err: err}
				delete(c.pending, id)
			}
			c.mu.Unlock()
			return
		}
		var m struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(b, &m) != nil || m.ID == 0 {
			continue // イベントは使わない
		}
		c.mu.Lock()
		ch := c.pending[m.ID]
		delete(c.pending, m.ID)
		c.mu.Unlock()
		if ch == nil {
			continue
		}
		if m.Error != nil {
			ch <- cdpResult{err: errors.New(m.Error.Message)}
		} else {
			ch <- cdpResult{result: m.Result}
		}
	}
}

func (c *cdp) Close() error { return c.ws.Close() }

// Done は接続が切れたら閉じる
func (c *cdp) Done() <-chan struct{} { return c.done }

// Call はメソッドを呼び、結果を out に読む（out が nil なら読まない）
func (c *cdp) Call(ctx context.Context, method string, params, out any) error {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.nextID++
	id := c.nextID
	ch := make(chan cdpResult, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	if params == nil {
		params = struct{}{}
	}
	b, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err != nil {
		return err
	}
	if err := c.ws.WriteText(b); err != nil {
		return err
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return fmt.Errorf("%s: %w", method, r.err)
		}
		if out != nil {
			return json.Unmarshal(r.result, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("%s: %w", method, ctx.Err())
	}
}

type cdpCookie struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Cookie は url に送られる name の Cookie の値（なければ空）
func (c *cdp) Cookie(ctx context.Context, url, name string) (string, error) {
	var res struct {
		Cookies []cdpCookie `json:"cookies"`
	}
	if err := c.Call(ctx, "Network.getCookies", map[string]any{"urls": []string{url}}, &res); err != nil {
		return "", err
	}
	for _, ck := range res.Cookies {
		if ck.Name == name {
			return ck.Value, nil
		}
	}
	return "", nil
}

// SetCookie は server が渡すのと同じ形（HttpOnly、SameSite=Lax）で Cookie を入れる
func (c *cdp) SetCookie(ctx context.Context, url, name, value string, expires time.Time) error {
	return c.Call(ctx, "Network.setCookie", map[string]any{
		"url": url, "name": name, "value": value, "path": "/",
		"httpOnly": true, "sameSite": "Lax", "expires": expires.Unix(),
	}, nil)
}

func (c *cdp) DeleteCookie(ctx context.Context, url, name string) error {
	return c.Call(ctx, "Network.deleteCookies", map[string]any{"url": url, "name": name}, nil)
}

func (c *cdp) Navigate(ctx context.Context, url string) error {
	return c.Call(ctx, "Page.navigate", map[string]any{"url": url}, nil)
}

func (c *cdp) Reload(ctx context.Context) error {
	return c.Call(ctx, "Page.reload", map[string]any{"ignoreCache": true}, nil)
}

// Location はページの URL（JavaScript が止まっていれば時間切れになる）
func (c *cdp) Location(ctx context.Context) (string, error) {
	var res struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	err := c.Call(ctx, "Runtime.evaluate", map[string]any{"expression": "location.href", "returnByValue": true}, &res)
	return res.Result.Value, err
}
