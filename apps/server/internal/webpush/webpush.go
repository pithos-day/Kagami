// Package webpush はブラウザの push サービスを通して通知を送る（RFC 8030）。
// 中身はブラウザの鍵で暗号化し（RFC 8291）、push サービスには読めない。送り主は VAPID（RFC 8292）の署名で示す
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	saltLen   = 16
	authLen   = 16
	recordLen = 4096
	// MaxPayload は送れる中身の長さ。push サービスは暗号化したあとで 4096 バイトまで受け取る
	MaxPayload = 3000
	// 端末がオフラインのとき、push サービスが預かっておく時間
	ttl = 24 * time.Hour
	// VAPID の署名の有効期間（RFC 8292 では 24 時間まで）
	tokenTTL = 12 * time.Hour
)

// ErrGone は購読がもう無効（ブラウザで通知を止めた、アプリを消した）。もう送らない
var ErrGone = errors.New("通知の購読はもう無効です")

var b64 = base64.RawURLEncoding

// Subscription はブラウザの PushSubscription。鍵は base64url
type Subscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// pushHosts はブラウザが使う push サービス。ログインした人が送り先を決めるので、
// LAN の中の機器などに送らせないよう、知っているサービスだけに限る
var pushHosts = []string{
	"fcm.googleapis.com",         // Chrome・Edge（Android）など
	".push.services.mozilla.com", // Firefox
	".push.apple.com",            // Safari
	".notify.windows.com",        // Edge（Windows）
	"jmt17.google.com",           // Chrome（一部の版）
}

// Validate は購読の形と、送り先が知っている push サービスかを確かめる
func (s Subscription) Validate() error {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") || len(s.Endpoint) > 2048 {
		return errors.New("通知の送り先が正しくありません")
	}
	known := false
	for _, h := range pushHosts {
		if host := strings.ToLower(u.Hostname()); host == h || (h[0] == '.' && strings.HasSuffix(host, h)) {
			known = true
		}
	}
	if !known {
		return errors.New("このブラウザの通知の送り先には対応していません")
	}
	_, _, err = s.keys()
	return err
}

func (s Subscription) keys() (*ecdh.PublicKey, []byte, error) {
	// パディング（=）付きで渡すブラウザもある
	raw, err := b64.DecodeString(strings.TrimRight(s.P256dh, "="))
	if err != nil {
		return nil, nil, errors.New("通知の鍵が正しくありません")
	}
	pub, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil, nil, errors.New("通知の鍵が正しくありません")
	}
	auth, err := b64.DecodeString(strings.TrimRight(s.Auth, "="))
	if err != nil || len(auth) != authLen {
		return nil, nil, errors.New("通知の鍵が正しくありません")
	}
	return pub, auth, nil
}

// NewKey は VAPID の秘密鍵を作る（base64url）
func NewKey() (string, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	raw, err := k.Bytes()
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(raw), nil
}

// Sender は VAPID の鍵で通知を送る
type Sender struct {
	key    *ecdsa.PrivateKey
	public string
	// subject は送り主の連絡先（https の URL か mailto:）。push サービスが問題を知らせるときに使う
	subject string
	client  *http.Client
}

// NewSender の key は NewKey で作った鍵
func NewSender(key, subject string, client *http.Client) (*Sender, error) {
	raw, err := b64.DecodeString(key)
	if err != nil {
		return nil, fmt.Errorf("VAPID の鍵を読めません: %w", err)
	}
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, fmt.Errorf("VAPID の鍵を読めません: %w", err)
	}
	pub, err := k.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	// 送り先はブラウザが決めた URL なので、そこから別の場所へは飛ばない
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Sender{key: k, public: b64.EncodeToString(pub), subject: subject, client: &c}, nil
}

// PublicKey はブラウザの購読に渡す公開鍵（applicationServerKey、base64url）
func (s *Sender) PublicKey() string { return s.public }

// Send は payload を暗号化して送る。購読が無効になっていたら ErrGone
func (s *Sender) Send(ctx context.Context, sub Subscription, payload []byte) error {
	if len(payload) > MaxPayload {
		return errors.New("通知が長すぎます")
	}
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	salt := make([]byte, saltLen)
	rand.Read(salt)
	body, err := encrypt(sub, payload, ephemeral, salt)
	if err != nil {
		return err
	}
	token, err := s.token(sub.Endpoint, time.Now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "vapid t="+token+", k="+s.public)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", fmt.Sprint(int(ttl.Seconds())))
	req.Header.Set("Urgency", "normal")
	res, err := s.client.Do(req)
	if err != nil {
		// エラーには送り先の URL（知っていれば通知を送れる）が入るので、中の理由だけにする
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("push サービスにつながりません: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode/100 != 2:
		detail, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		return fmt.Errorf("push サービスが断りました: %s %s", res.Status, bytes.TrimSpace(detail))
	}
	return nil
}

// encrypt は RFC 8291 の形（aes128gcm）に暗号化する
func encrypt(sub Subscription, payload []byte, ephemeral *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	browser, auth, err := sub.keys()
	if err != nil {
		return nil, err
	}
	shared, err := ephemeral.ECDH(browser)
	if err != nil {
		return nil, err
	}
	public := ephemeral.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, auth, "WebPush: info\x00"+string(browser.Bytes())+string(public), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := append([]byte{}, salt...)
	out = binary.BigEndian.AppendUint32(out, recordLen)
	out = append(out, byte(len(public)))
	out = append(out, public...)
	// 末尾の 2 は、これが最後のレコードという印
	return gcm.Seal(out, nonce, append(append([]byte{}, payload...), 2), nil), nil
}

// token は送り先の push サービスに見せる署名（ES256 の JWT）
func (s *Sender) token(endpoint string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(tokenTTL).Unix(),
		"sub": s.subject,
	})
	if err != nil {
		return "", err
	}
	signed := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signed))
	r, sv, err := ecdsa.Sign(rand.Reader, s.key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	sv.FillBytes(sig[32:])
	return signed + "." + b64.EncodeToString(sig), nil
}
