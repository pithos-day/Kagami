package webpush

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

func decode(t *testing.T, s string) []byte {
	t.Helper()
	b, err := b64.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// RFC 8291 の付録 A の例
var rfcSub = Subscription{
	Endpoint: "https://fcm.googleapis.com/fcm/send/x",
	P256dh:   "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
	Auth:     "BTBZMqHH6r4Tts7J_aSIgg",
}

func TestEncryptMatchesRFC8291(t *testing.T) {
	key, err := ecdh.P256().NewPrivateKey(decode(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encrypt(rfcSub, []byte("When I grow up, I want to be a watermelon"), key, decode(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Fatalf("RFC の例と違う:\n%s\n%s", b64.EncodeToString(got), want)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newSender(t *testing.T, f roundTrip) *Sender {
	t.Helper()
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSender(key, "https://example.com", &http.Client{Transport: f})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Status: http.StatusText(code), Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func TestSendSignsForPushService(t *testing.T) {
	var req *http.Request
	s := newSender(t, func(r *http.Request) (*http.Response, error) { req = r; return reply(201, ""), nil })
	if err := s.Send(context.Background(), rfcSub, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if req.Header.Get("Content-Encoding") != "aes128gcm" || req.Header.Get("TTL") != "86400" {
		t.Fatalf("ヘッダー: %v", req.Header)
	}
	token, key, ok := strings.Cut(strings.TrimPrefix(req.Header.Get("Authorization"), "vapid t="), ", k=")
	if !ok || key != s.PublicKey() {
		t.Fatalf("Authorization: %s", req.Header.Get("Authorization"))
	}
	parts := strings.Split(token, ".")
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	if err := json.Unmarshal(decode(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	left := time.Until(time.Unix(claims.Exp, 0))
	if claims.Aud != "https://fcm.googleapis.com" || claims.Sub != "https://example.com" || left <= 0 || left > 24*time.Hour {
		t.Fatalf("署名の中身: %+v", claims)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	sig := decode(t, parts[2])
	if !ecdsa.Verify(&s.key.PublicKey, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("署名を確かめられない")
	}
}

func TestSendErrors(t *testing.T) {
	for _, code := range []int{404, 410} {
		s := newSender(t, func(*http.Request) (*http.Response, error) { return reply(code, ""), nil })
		if err := s.Send(context.Background(), rfcSub, nil); !errors.Is(err, ErrGone) {
			t.Fatalf("%d は購読が無効: %v", code, err)
		}
	}
	s := newSender(t, func(*http.Request) (*http.Response, error) { return reply(403, "BadJwtToken"), nil })
	if err := s.Send(context.Background(), rfcSub, nil); err == nil || errors.Is(err, ErrGone) || !strings.Contains(err.Error(), "BadJwtToken") {
		t.Fatalf("断られた理由を返す: %v", err)
	}
	s = newSender(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("timeout") })
	if err := s.Send(context.Background(), rfcSub, nil); err == nil || strings.Contains(err.Error(), "fcm/send") {
		t.Fatalf("エラーに送り先の URL を出さない: %v", err)
	}
	// 転送されても、別の場所へは送らない
	calls := 0
	s = newSender(t, func(*http.Request) (*http.Response, error) {
		calls++
		r := reply(307, "")
		r.Header.Set("Location", "http://192.168.1.1/")
		return r, nil
	})
	if err := s.Send(context.Background(), rfcSub, nil); err == nil || calls != 1 {
		t.Fatalf("転送先には送らない: %v %d", err, calls)
	}
}

func TestValidate(t *testing.T) {
	if err := rfcSub.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{
		"http://fcm.googleapis.com/x",
		"https://192.168.1.10:8888/api/reserves/1",
		"https://fcm.googleapis.com:8443/x",
		"https://fcm.googleapis.com.example.com/x",
		"https://evilpush.apple.com.example.com/x",
		"https://user@fcm.googleapis.com/x",
		"",
	} {
		s := rfcSub
		s.Endpoint = endpoint
		if s.Validate() == nil {
			t.Fatalf("%q は断る", endpoint)
		}
	}
	for _, endpoint := range []string{"https://web.push.apple.com/x", "https://updates.push.services.mozilla.com/wpush/v2/x", "https://wns2-par02p.notify.windows.com/w/?token=x"} {
		s := rfcSub
		s.Endpoint = endpoint
		if err := s.Validate(); err != nil {
			t.Fatalf("%q: %v", endpoint, err)
		}
	}
	s := rfcSub
	s.P256dh = "AAAA"
	if s.Validate() == nil {
		t.Fatal("鍵の形が違えば断る")
	}
}
