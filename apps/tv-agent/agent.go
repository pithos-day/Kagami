package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// ページが生きているかを確かめる間隔と、続けて答えなかったら Chromium を起動し直す回数
	watchInterval = 10 * time.Second
	watchFailures = 3
	// これだけの回数ごとに、新しい版（kagami-tv と視聴用ページ）を確かめる
	versionEvery = 30
	// server や Chromium とつながらなかったときに、やり直すまでの時間
	retryDelay = 5 * time.Second
	// Chromium の DevTools が開くまで待つ時間
	browserStartTimeout = 60 * time.Second
	// Cookie に付ける期限（server が渡す Cookie と同じく長くする）
	cookieTTL = 10 * 365 * 24 * time.Hour
)

type agent struct {
	st  state
	cfg config
	k   *kagami
	upd *updater
	cec *cec
	log *slog.Logger

	// tokenChanged は視聴用ページで登録し直したとき（SSE をつなぎ直す）
	tokenChanged chan struct{}
	// pulseRetryCard は、PipeWire で HDMI の出力が見つからず、画面が出たあとに探し直す ALSA のカード（なければ空）
	pulseRetryCard string
	// audioWaitsTV は、起動したときに TV が消えていて、音を出す HDMI の口がまだ決まっていないか
	audioWaitsTV bool
	// versionMu は版の確認を同時にしないようにする。pageVersion は最後に見た視聴用ページの版
	versionMu   sync.Mutex
	pageVersion string
}

func runAgent(ctx context.Context, st state, log *slog.Logger) error {
	cfg, err := st.loadConfig()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	sha, err := fileSHA256(exe)
	if err != nil {
		return err
	}
	k := newKagami(cfg.Server)
	logf := func(msg string, args ...any) { log.Info(msg, args...) }
	a := &agent{
		st: st, cfg: cfg, k: k, log: log,
		upd:          &updater{k: k, exe: exe, sha: sha, log: logf},
		tokenChanged: make(chan struct{}, 1),
	}
	if cfg.cecEnabled() {
		a.cec = newCEC(logf)
	}
	if a.cec != nil {
		defer a.cec.watch(ctx, a.tvTurnedOff)()
	}
	log.Info("kagami-tv を起動します", "server", cfg.Server, "sha", short(sha), "cec", a.cec != nil)

	// 起動したらまず新しい版を確かめる（server につながらなければ今のまま動く）
	if err := a.upd.check(ctx); errors.Is(err, errUpdated) {
		return err
	} else if err != nil {
		log.Warn("新しい版を確かめられません", "err", err)
	}
	for {
		err := a.session(ctx)
		if errors.Is(err, errUpdated) || ctx.Err() != nil {
			return err
		}
		log.Warn("視聴用ページを開き直します", "err", err)
		if sleepCtx(ctx, retryDelay) != nil {
			return nil
		}
		// 新しい版は視聴用ページを開いたあとに確かめるので、開けないまま続くときはここで確かめる（直した版に入れ替われるように）
		if err := a.upd.check(ctx); errors.Is(err, errUpdated) {
			return err
		}
	}
}

var errBrowserExited = errors.New("Chromium が終了しました")

// session は Chromium を 1 回起動し、終わるか止まるまで見張る
func (a *agent) session(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	cmd, err := a.startBrowser(ctx)
	if err != nil {
		return err
	}
	// 終了は何か所でも待てるよう、値を送らずに閉じて知らせる（exitErr は閉じたあとに読む）
	exited := make(chan struct{})
	var exitErr error
	go func() {
		exitErr = cmd.Wait()
		close(exited)
	}()
	defer func() {
		// cage ごと止める（cage の子の Chromium も同じプロセスグループ）
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-exited
		}
	}()

	page, err := a.waitPage(ctx, exited)
	if errors.Is(err, errBrowserExited) {
		return fmt.Errorf("%w: %v", err, exitErr)
	}
	if err != nil {
		return err
	}
	defer page.Close()
	// ページにつながったので、画面は出ている
	if card := a.pulseRetryCard; card != "" {
		go a.retryPulseSink(ctx, card)
	} else if a.audioWaitsTV {
		go a.waitTVAudio(ctx)
	}
	if err := a.openTVPage(ctx, page); err != nil {
		return err
	}

	errc := make(chan error, 2)
	go func() { errc <- a.watch(ctx, page) }()
	go func() { errc <- a.follow(ctx, page) }()
	select {
	case err := <-errc:
		return err
	case <-exited:
		return fmt.Errorf("%w: %v", errBrowserExited, exitErr)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *agent) startBrowser(ctx context.Context) (*exec.Cmd, error) {
	if err := disableTranslate(a.st.path("chromium")); err != nil {
		a.log.Warn("Chromium の翻訳を切れません", "err", err)
	}
	argv := append([]string{}, a.cfg.browser()...)
	var displayEnv []string
	if noDisplay("/") {
		a.log.Info("TV が消えているので、仮の画面で起動します。TV がつくと TV に映します")
		argv, displayEnv = withVirtualDisplay(argv)
	}
	cache := filepath.Join(os.TempDir(), "kagami-tv-cache")
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		// SD カードに書かないよう、キャッシュはメモリ上（/run/user/...）に置く
		cache = filepath.Join(dir, "kagami-tv-cache")
	}
	argv = append(argv,
		"--user-data-dir="+a.st.path("chromium"),
		"--disk-cache-dir="+cache,
		"--remote-debugging-port="+strconv.Itoa(a.cfg.debugPort()),
		"--kiosk",
		"--noerrdialogs",
		"--no-first-run",
		"--no-default-browser-check",
		"--password-store=basic",
		"--disable-session-crashed-bubble",
		"--disable-infobars",
		"--disable-features=Translate,MediaRouter",
		// 視聴用ページは日本語。UI の言語（OS のロケール）と違うと、Chromium が翻訳を勧めてくる
		"--lang=ja",
		"--accept-lang=ja",
		// 音ありで自動再生する（TV の前で再生のボタンを押す人はいない）
		"--autoplay-policy=no-user-gesture-required",
	)
	argv = append(argv, a.audioArgs(ctx)...)
	argv = append(argv, a.cfg.BrowserArgs...)
	argv = append(argv, "about:blank")
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), displayEnv...)
	if env, err := hiddenCursorEnv(a.st.path("cursors")); err != nil {
		a.log.Warn("マウスカーソルを消せません", "err", err)
	} else {
		cmd.Env = append(cmd.Env, env...)
	}
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("Chromium を起動できません（%s）: %w", strings.Join(a.cfg.browser(), " "), err)
	}
	return cmd, nil
}

// waitPage は Chromium の DevTools が開くのを待って、ページにつなぐ
func (a *agent) waitPage(ctx context.Context, exited <-chan struct{}) (*cdp, error) {
	deadline := time.Now().Add(browserStartTimeout)
	for {
		dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		page, err := dialPage(dctx, a.cfg.debugPort())
		cancel()
		if err == nil {
			return page, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("Chromium の DevTools につながりません: %w", err)
		}
		select {
		case <-exited:
			return nil, errBrowserExited
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// openTVPage は保存したトークンを Cookie にして、視聴用ページを開く。
// 登録が消されていれば Cookie を消し、ページで登録し直せるようにする
func (a *agent) openTVPage(ctx context.Context, page *cdp) error {
	token := a.st.token()
	if token != "" {
		if _, err := a.k.self(ctx, token); errors.Is(err, errUnauthorized) {
			a.log.Info("この TV の登録が消されています。視聴用ページで登録し直してください")
			_ = a.st.setToken("")
			token = ""
		} else if err != nil {
			a.log.Warn("server につながりません。保存したトークンで開きます", "err", err)
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var err error
	if token != "" {
		err = page.SetCookie(cctx, a.cfg.Server, tvCookieName, token, time.Now().Add(cookieTTL))
	} else {
		err = page.DeleteCookie(cctx, a.cfg.Server, tvCookieName)
	}
	if err != nil {
		return err
	}
	return page.Navigate(cctx, a.tvURL())
}

func (a *agent) tvURL() string { return a.cfg.Server + "/tv" }

// watch はページが生きているか、視聴用ページを開いているかを確かめる。
// 視聴用ページで登録されたら、Chromium の Cookie からトークンを読んで保存する
func (a *agent) watch(ctx context.Context, page *cdp) error {
	failures := 0
	for tick := 1; ; tick++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-page.Done():
			return errors.New("Chromium の DevTools との接続が切れました")
		case <-time.After(watchInterval):
		}
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		loc, err := page.Location(cctx)
		if err == nil && !strings.HasPrefix(loc, a.tvURL()) {
			a.log.Info("視聴用ページに戻します", "url", loc)
			err = page.Navigate(cctx, a.tvURL())
		}
		if err == nil {
			err = a.saveToken(cctx, page)
		}
		cancel()
		if err != nil {
			failures++
			a.log.Warn("ページが答えません", "failures", failures, "err", err)
			if failures >= watchFailures {
				return fmt.Errorf("ページが %d 回続けて答えませんでした", failures)
			}
			continue
		}
		failures = 0
		if tick%versionEvery == 0 {
			if err := a.checkVersions(ctx, page); errors.Is(err, errUpdated) {
				return err
			}
		}
	}
}

func (a *agent) saveToken(ctx context.Context, page *cdp) error {
	cookie, err := page.Cookie(ctx, a.cfg.Server, tvCookieName)
	if err != nil || cookie == "" || cookie == a.st.token() {
		return err
	}
	if err := a.st.setToken(cookie); err != nil {
		return err
	}
	a.log.Info("この TV のトークンを保存しました")
	select {
	case a.tokenChanged <- struct{}{}:
	default:
	}
	return nil
}

// checkVersions は kagami-tv と視聴用ページの新しい版を確かめる。ページが新しくなっていれば読み込み直す
func (a *agent) checkVersions(ctx context.Context, page *cdp) error {
	a.versionMu.Lock()
	defer a.versionMu.Unlock()
	if err := a.upd.check(ctx); errors.Is(err, errUpdated) {
		return err
	} else if err != nil {
		a.log.Warn("新しい kagami-tv を確かめられません", "err", err)
	}
	if a.cec != nil {
		if name, err := a.k.appName(ctx); err == nil {
			a.cec.configure(ctx, name)
		}
	}
	v, err := a.k.pageVersion(ctx)
	if err != nil {
		// デプロイの途中などで取れなければ、次の機会に比べる
		return nil
	}
	if a.pageVersion != "" && v != a.pageVersion {
		a.log.Info("視聴用ページが新しくなったので、読み込み直します")
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := page.Reload(cctx); err != nil {
			return err
		}
	}
	a.pageVersion = v
	return nil
}

// follow は server から TV の状態を受け取り続ける。スマホで TV をつけた・消したら、CEC で TV の電源も変える。
// つなぐたびに新しい版も確かめる（server を再起動したら、デプロイしたかもしれない）
func (a *agent) follow(ctx context.Context, page *cdp) error {
	for {
		token := a.st.token()
		if token != "" {
			if err := a.checkVersions(ctx, page); err != nil {
				return err
			}
			known, power := false, false
			err := a.k.events(ctx, token, a.upd.sha, func(tv tvState) {
				if known && power != tv.Power && a.cec != nil {
					// ページが切れて server がオフにしたときは、だれも消していないので TV は消さない
					if tv.Power || tv.Connected {
						a.cec.setPower(ctx, tv.Power)
					}
				}
				known, power = true, tv.Power
			})
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !errors.Is(err, errUnauthorized) {
				a.log.Warn("TV の状態を受け取れません。つなぎ直します", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-a.tokenChanged:
		case <-time.After(retryDelay):
		}
	}
}

// tvTurnedOff は、TV がリモコンなどで消されたことを server に知らせる。再生を止めて、チューナーを空けるため
func (a *agent) tvTurnedOff(ctx context.Context) {
	token := a.st.token()
	if token == "" {
		return
	}
	var err error
	for range 3 {
		if err = a.k.turnedOff(ctx, token); err == nil || errors.Is(err, errUnauthorized) {
			break
		}
		if sleepCtx(ctx, retryDelay) != nil {
			return
		}
	}
	if err != nil {
		a.log.Warn("TV が消えたことを server に知らせられません", "err", err)
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// disableTranslate はプロファイルの設定で翻訳を切る（今の Chromium では --disable-features=Translate が効かない）。
// ほかの設定は Chromium が書いたものを残す
func disableTranslate(profile string) error {
	path := filepath.Join(profile, "Default", "Preferences")
	prefs := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &prefs); err != nil {
			prefs = map[string]any{}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	translate, _ := prefs["translate"].(map[string]any)
	if translate == nil {
		translate = map[string]any{}
	}
	if translate["enabled"] == false {
		return nil
	}
	translate["enabled"] = false
	prefs["translate"] = translate
	b, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}
