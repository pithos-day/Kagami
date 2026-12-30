#!/bin/sh
# kagami-tv を TV につないだ端末（Raspberry Pi OS Lite など Debian 系）に入れる。root で一度だけ流す:
#   curl -fsSL @KAGAMI_URL@/api/tv/agent/install.sh | sudo sh
# 入れたあとは、kagami-tv が Kagami の server から自分で更新する。もう一度流すと設定とユニットを書き直す
set -eu

KAGAMI_URL='@KAGAMI_URL@'
USER_NAME=kagami-tv
STATE_DIR=/var/lib/kagami-tv
UNIT=/etc/systemd/system/kagami-tv.service

if [ "$(id -u)" -ne 0 ]; then
	echo "root で実行してください（sudo sh）" >&2
	exit 1
fi

case "$(uname -m)" in
aarch64 | arm64) ARCH=arm64 ;;
x86_64 | amd64) ARCH=amd64 ;;
armv7l | armv6l) ARCH=arm ;;
*)
	echo "この CPU（$(uname -m)）向けの kagami-tv はありません" >&2
	exit 1
	;;
esac

echo "==> 必要なパッケージを入れます"
apt-get update -q
# cage: Chromium だけを全画面で出す Wayland のコンポジタ。v4l-utils: CEC（cec-ctl）。fonts-noto-cjk: 日本語の文字。
# pipewire: 映像の音とデータ放送の効果音を混ぜる（Pi の HDMI の ALSA デバイスは同時に 1 つしか開けない）。
# pulseaudio-utils: 音を出す HDMI の口を選ぶ（pactl）。libcap2-bin: cec-ctl に権限を付ける（setcap）
DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends \
	cage chromium v4l-utils fonts-noto-cjk ca-certificates curl libpam-systemd dbus \
	pipewire pipewire-pulse wireplumber pulseaudio-utils libcap2-bin

echo "==> ユーザー $USER_NAME を用意します"
if ! id "$USER_NAME" >/dev/null 2>&1; then
	useradd --system --home-dir "$STATE_DIR" --shell /usr/sbin/nologin "$USER_NAME"
fi
# 画面・GPU・音・CEC（video）を使う
for group in video render audio input; do
	if getent group "$group" >/dev/null; then usermod -aG "$group" "$USER_NAME"; fi
done
install -d -o "$USER_NAME" -g "$USER_NAME" -m 0700 "$STATE_DIR" "$STATE_DIR/bin"

echo "==> TV の電源を入れるための cec-ctl を用意します"
# 電源を切ると HDMI の接続も切る TV には、再生機器を名乗って電源オンを送る必要があり、CAP_SYS_RAWIO が要る。
# 強い権限なので kagami-tv や Chromium には付けず、kagami-tv のユーザーだけが動かせる cec-ctl の写しに付ける
CEC_DIR=/usr/local/libexec/kagami-tv
install -d -m 0755 "$CEC_DIR"
install -o root -g "$USER_NAME" -m 0750 "$(command -v cec-ctl)" "$CEC_DIR/cec-ctl"
setcap cap_sys_rawio+ep "$CEC_DIR/cec-ctl" ||
	echo "cec-ctl に権限を付けられません。TV によっては、スマホから電源を入れられません" >&2

echo "==> kagami-tv（linux-$ARCH）を取ってきます"
tmp="$(mktemp)"
curl -fsSL "$KAGAMI_URL/api/tv/agent/kagami-tv-linux-$ARCH" -o "$tmp"
install -o "$USER_NAME" -g "$USER_NAME" -m 0755 "$tmp" "$STATE_DIR/bin/kagami-tv"
rm -f "$tmp"

# 設定は server の URL だけ書き換え、ほかに足した項目は残す
if [ -f "$STATE_DIR/config.json" ]; then
	"$STATE_DIR/bin/kagami-tv" set-server "$KAGAMI_URL" --state-dir "$STATE_DIR"
else
	printf '{\n  "server": "%s"\n}\n' "$KAGAMI_URL" >"$STATE_DIR/config.json"
fi
chown "$USER_NAME:$USER_NAME" "$STATE_DIR/config.json"
chmod 0600 "$STATE_DIR/config.json"

echo "==> 画面を 1080p にします"
# KMS（vc4-kms-v3d）では config.txt の hdmi_mode が効かないので、カーネルの引数で決める
CMDLINE=/boot/firmware/cmdline.txt
[ -f "$CMDLINE" ] || CMDLINE=/boot/cmdline.txt
NEED_REBOOT=
if [ -f "$CMDLINE" ] && ! grep -q 'video=HDMI-A-' "$CMDLINE"; then
	sed -i '1 s/$/ video=HDMI-A-1:1920x1080@60 video=HDMI-A-2:1920x1080@60/' "$CMDLINE"
	NEED_REBOOT=1
fi

echo "==> systemd のユニットを入れます"
# cage は画面（seat）を使うので、tty1 にログインしたセッションとして動かす
cat >/etc/pam.d/kagami-tv <<'EOF'
auth     required pam_unix.so nullok
account  required pam_unix.so
session  required pam_unix.so
session  required pam_systemd.so
EOF
cat >"$UNIT" <<EOF
[Unit]
Description=Kagami TV（TV につないだ端末の視聴用ページと CEC）
After=systemd-user-sessions.service network-online.target dbus.socket systemd-logind.service getty@tty1.service
Wants=network-online.target dbus.socket systemd-logind.service
Conflicts=getty@tty1.service

[Service]
User=$USER_NAME
PAMName=kagami-tv
TTYPath=/dev/tty1
TTYReset=yes
TTYVHangup=yes
TTYVTDisallocate=yes
StandardInput=tty-fail
StandardOutput=journal
StandardError=journal
UtmpIdentifier=tty1
UtmpMode=user
ExecStart=$STATE_DIR/bin/kagami-tv run --state-dir $STATE_DIR
# 自分で更新したあとは終了して、ここで起動し直してもらう
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable kagami-tv.service
# 入れ直したときは、PipeWire などを入れる前から動いているユーザーのサービスも止め、新しく入れたものから起動し直す
systemctl stop kagami-tv.service
systemctl stop "user@$(id -u "$USER_NAME").service" 2>/dev/null || true
systemctl start kagami-tv.service

echo
echo "kagami-tv を入れました。TV に出るコードを、管理者のアカウントで $KAGAMI_URL/remote から入力してください"
if [ -n "$NEED_REBOOT" ]; then
	echo "画面の解像度を変えたので、再起動してください（sudo reboot）"
fi
