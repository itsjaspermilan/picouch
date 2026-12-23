#!/bin/bash
# PiCouch installer for Raspberry Pi OS Lite (64-bit, Debian 13 "trixie") or Debian 13.
# Turns the machine into a PiCouch TV appliance: auto-login into a kiosk
# Wayland session (sway) that runs picouchd and the TV shell.
#
# Usage: sudo ./install.sh --binary /path/to/picouchd
# Safe to re-run; it updates files in place.
set -euo pipefail

PICOUCH_USER=picouch
BINARY=""

while [ $# -gt 0 ]; do
	case "$1" in
	--binary) BINARY="$2"; shift 2 ;;
	--user) PICOUCH_USER="$2"; shift 2 ;;
	-h | --help) sed -n '2,8p' "$0"; exit 0 ;;
	*) echo "Unknown option: $1" >&2; exit 2 ;;
	esac
done

log() { printf '\033[1;33m==>\033[0m %s\n' "$*"; }
die() { printf '\033[1;31mError:\033[0m %s\n' "$*" >&2; exit 1; }

# Write stdin to $1; set SESSION_CHANGED=1 when the content differs (the kiosk session must restart).
SESSION_CHANGED=0
write_session_file() {
	local tmp
	tmp=$(mktemp)
	cat >"$tmp"
	if cmp -s "$tmp" "$1"; then
		rm -f "$tmp"
	else
		install -m 0644 "$tmp" "$1"
		rm -f "$tmp"
		SESSION_CHANGED=1
	fi
}

[ "$(id -u)" -eq 0 ] || die "run as root (sudo)"
[ -n "$BINARY" ] || die "--binary is required until release downloads exist"
[ -x "$BINARY" ] || die "$BINARY is not an executable"
. /etc/os-release
[ "${VERSION_CODENAME:-}" = trixie ] || log "Warning: tested on Debian 13 (trixie); this is ${PRETTY_NAME:-unknown}"

# A Pi has no clock battery: until NTP syncs, apt rejects package lists as "not live yet".
if command -v timedatectl >/dev/null && [ "$(timedatectl show -p NTP --value 2>/dev/null)" = yes ]; then
	for _ in $(seq 60); do
		[ "$(timedatectl show -p NTPSynchronized --value)" = yes ] && break
		[ "${_}" = 1 ] && log "Waiting for the clock to sync"
		sleep 1
	done
fi

log "Installing packages"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq --no-install-recommends \
	sway greetd chromium mpv mesa-vulkan-drivers curl ca-certificates v4l-utils avahi-daemon unattended-upgrades polkitd network-manager \
	pipewire pipewire-pulse wireplumber rtkit \
	fonts-inter fonts-jetbrains-mono fonts-noto-core fonts-noto-color-emoji >/dev/null

log "Setting up user '$PICOUCH_USER'"
if ! id "$PICOUCH_USER" >/dev/null 2>&1; then
	useradd --create-home --shell /bin/bash "$PICOUCH_USER"
fi
for g in video render input audio; do
	getent group "$g" >/dev/null && usermod -aG "$g" "$PICOUCH_USER"
done
USER_HOME=$(getent passwd "$PICOUCH_USER" | cut -d: -f6)

log "Installing picouchd"
install -m 0755 "$BINARY" /usr/local/bin/picouchd

log "Writing session config"
install -d /etc/picouch /etc/wireplumber/wireplumber.conf.d
WIREPLUMBER_CONF=/etc/wireplumber/wireplumber.conf.d/50-picouch-hdmi.conf
old_audio=$(cat "$WIREPLUMBER_CONF" 2>/dev/null || true)
cat >"$WIREPLUMBER_CONF" <<'EOF'
# PiCouch: keep HDMI audio running. TVs and receivers take a moment to lock onto
# a new audio signal, which cuts off the first second of every video.
monitor.alsa.rules = [
  {
    matches = [ { node.name = "~alsa_output.*" } ]
    actions = { update-props = { session.suspend-timeout-seconds = 0 } }
  }
]

# The TV owns the volume; PiCouch sends full-scale audio.
wireplumber.settings = {
  device.routes.default-sink-volume = 1.0
}
EOF
AUDIO_CHANGED=0
[ "$old_audio" = "$(cat "$WIREPLUMBER_CONF")" ] || AUDIO_CHANGED=1

write_session_file /etc/picouch/sway.conf <<'EOF'
# PiCouch kiosk session. Managed by install.sh; local changes are overwritten.
default_border none
default_floating_border none
focus_follows_mouse no
seat * hide_cursor 1000
output * bg #0b0d12 solid_color
# The UI is drawn for 1080p, and TVs often prefer 4K at 30 Hz, which halves the frame rate
# and quadruples the pixels the Pi has to draw. Sway falls back to the preferred mode if 1080p60 is missing.
output * mode 1920x1080@60Hz
for_window [app_id=".*"] fullscreen enable
# Except the shell (Chromium --kiosk asks for fullscreen too): with no borders it fills the
# screen anyway, and when sway hands fullscreen from it to a new mpv window it keeps
# showing the shell, so the video plays with no picture.
for_window [app_id="^chrome-127\.0\.0\.1__"] fullscreen disable
# YouTube lives on its own workspace; picouchd switches to it once it has loaded.
for_window [app_id="^picouch-youtube$"] move container to workspace youtube
# A keyboard's Home key always comes back to PiCouch, even from inside YouTube.
bindsym --no-repeat Home exec curl -sf -m 2 -X POST -d '{"key":"home"}' http://127.0.0.1:8099/api/input

exec systemctl --user import-environment WAYLAND_DISPLAY SWAYSOCK XDG_CURRENT_DESKTOP
exec systemctl --user start picouch-session.target
EOF

UNIT_DIR=/etc/systemd/user
cat >"$UNIT_DIR/picouch-session.target" <<'EOF'
[Unit]
Description=PiCouch TV session
Wants=picouchd.service picouch-shell.service
EOF

cat >"$UNIT_DIR/picouchd.service" <<'EOF'
[Unit]
Description=PiCouch daemon
PartOf=picouch-session.target

[Service]
# Optional overrides, e.g. PICOUCHD_ARGS=--allow-remote
EnvironmentFile=-/etc/picouch/picouchd.env
ExecStart=/usr/local/bin/picouchd $PICOUCHD_ARGS
Restart=always
RestartSec=2
EOF

cat >"$UNIT_DIR/picouch-shell.service" <<'EOF'
[Unit]
Description=PiCouch TV shell (Chromium kiosk)
PartOf=picouch-session.target
After=picouchd.service

[Service]
# Optional extra Chromium flags, e.g. PICOUCH_SHELL_ARGS=--remote-debugging-port=9222
EnvironmentFile=-/etc/picouch/shell.env
ExecStartPre=/bin/sh -c 'until curl -sf -o /dev/null http://127.0.0.1:8099/api/status; do sleep 0.5; done'
ExecStart=/usr/bin/chromium --kiosk --app=http://127.0.0.1:8099/ \
  --ozone-platform=wayland --user-data-dir=%h/.local/share/picouch/shell-browser \
  --no-first-run --noerrdialogs --disable-infobars --disable-session-crashed-bubble \
  --disable-features=Translate,MediaRouter --autoplay-policy=no-user-gesture-required \
  --password-store=basic --check-for-update-interval=31536000 $PICOUCH_SHELL_ARGS
Restart=always
RestartSec=2
EOF

log "Announcing PiCouch on the network (for Home Assistant)"
install -d /etc/avahi/services
cat >/etc/avahi/services/picouch.service <<'EOF'
<?xml version="1.0" standalone="no"?>
<!DOCTYPE service-group SYSTEM "avahi-service.dtd">
<service-group>
  <name replace-wildcards="yes">PiCouch on %h</name>
  <service>
    <type>_picouch._tcp</type>
    <port>8099</port>
    <txt-record>path=/api</txt-record>
  </service>
</service-group>
EOF
systemctl enable --now avahi-daemon >/dev/null 2>&1 || true
systemctl reload avahi-daemon >/dev/null 2>&1 || true

log "Turning on automatic updates"
# Debian's security and point-release updates come from unattended-upgrades' defaults;
# Raspberry Pi OS adds the kernel and firmware from its own archive.
cat >/etc/apt/apt.conf.d/20auto-upgrades <<'EOF'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
APT::Periodic::AutocleanInterval "7";
EOF
cat >/etc/apt/apt.conf.d/52picouch-upgrades <<'EOF'
Unattended-Upgrade::Origins-Pattern {
	"origin=Raspberry Pi Foundation,codename=${distro_codename}";
};
// PiCouch reboots on its own schedule, never during playback (picouch-reboot.timer).
Unattended-Upgrade::Automatic-Reboot "false";
EOF
cat >/usr/local/sbin/picouch-reboot-if-needed <<'EOF'
#!/bin/sh
# Reboots after updates that need it: a new kernel, or a new Chromium, mpv or sway
# replacing the one running. Skips the night if something is playing.
need=""
[ -e /run/reboot-required ] && need="reboot-required"
boot=$(date -d "$(uptime -s)" +%s)
for f in /usr/lib/chromium/chromium /usr/bin/mpv /usr/bin/sway; do
	[ -e "$f" ] && [ "$(stat -c %Y "$f")" -gt "$boot" ] && need="$need ${f##*/}"
done
[ -n "$need" ] || exit 0
systemctl is-active --quiet picouch-update.service && exit 0
player=$(curl -fsS --max-time 5 http://127.0.0.1:8099/api/player 2>/dev/null)
if [ -n "$player" ] && ! echo "$player" | grep -q '"state":"\(idle\|error\)"'; then
	echo "Reboot needed ($need), but something is playing; trying again tomorrow"
	exit 0
fi
echo "Rebooting for updates ($need)"
systemctl reboot
EOF
chmod 0755 /usr/local/sbin/picouch-reboot-if-needed
cat >/etc/systemd/system/picouch-reboot.service <<'EOF'
[Unit]
Description=Reboot PiCouch after updates if nothing is playing

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/picouch-reboot-if-needed
EOF
cat >/etc/systemd/system/picouch-reboot.timer <<'EOF'
[Unit]
Description=Nightly check whether PiCouch needs a reboot for updates

[Timer]
OnCalendar=*-*-* 04:30
RandomizedDelaySec=30m

[Install]
WantedBy=timers.target
EOF
systemctl daemon-reload
systemctl enable --now picouch-reboot.timer >/dev/null 2>&1

log "Letting PiCouch install updates (Settings → Updates)"
# Runs as root; picouchd starts it through the polkit rule below and follows the
# status file. It installs everything pending, then restarts the Pi.
cat >/usr/local/sbin/picouch-update <<'EOF'
#!/bin/bash
set -u
dir=/run/picouch-update
log=/var/log/picouch-update.log
install -d -m 0755 "$dir"
status() { # phase percent [detail]
	printf '{"phase":"%s","percent":%s,"detail":"%s"}\n' "$1" "$2" "${3:-}" >"$dir/status.tmp"
	mv "$dir/status.tmp" "$dir/status.json"
}
scale() { # percent offset factor
	awk -v p="$1" -v o="$2" -v f="$3" 'BEGIN { printf "%.1f", o + p * f }'
}
fail() {
	status failed 0 "$1"
	echo "Update failed: $1" >>"$log"
	exit 1
}
exec 9>>"$log"
echo "== $(date -Is) update started" >&9
status checking 0
export DEBIAN_FRONTEND=noninteractive LC_ALL=C
apt-get -q -o DPkg::Lock::Timeout=600 update >&9 2>&1 || fail "Couldn't reach the update servers"
# apt reports progress on fd 3: "dlstatus:n:percent:what" while downloading,
# "pmstatus:package:percent:what" while installing. Downloads count as the first 30%.
{
	apt-get -y -q -o DPkg::Lock::Timeout=600 -o APT::Status-Fd=3 \
		-o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold \
		full-upgrade 3>&1 1>&9 2>&9
	echo "done:$?"
} | while IFS= read -r line; do
	IFS=: read -r -a f <<<"$line"
	case "${f[0]}" in
	dlstatus) status downloading "$(scale "${f[2]}" 0 0.3)" ;;
	pmstatus)
		# The package may carry its architecture ("libc6:arm64:42.8:…").
		pct=${f[2]}
		[[ $pct =~ ^[0-9.]+$ ]] || pct=${f[3]}
		status installing "$(scale "$pct" 30 0.7)" "${f[1]//[^A-Za-z0-9.+-]/}"
		;;
	done) [ "${f[1]}" = 0 ] || exit 1 ;;
	esac
done || fail "Installing the updates failed"
apt-get -q -y autoremove >&9 2>&1 || true
status restarting 100
echo "== $(date -Is) update done, restarting" >&9
sleep 3
systemctl reboot
EOF
chmod 0755 /usr/local/sbin/picouch-update
cat >/etc/systemd/system/picouch-update.service <<'EOF'
[Unit]
Description=Install updates and restart (started from PiCouch's Settings)
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/picouch-update
EOF
install -d -m 0755 /etc/polkit-1/rules.d
cat >/etc/polkit-1/rules.d/50-picouch.rules <<EOF
// Allow Wi-Fi scans and activation, but only edit the TV user's own profiles.
polkit.addRule(function(action, subject) {
	if (subject.user == "$PICOUCH_USER" &&
	    (action.id == "org.freedesktop.NetworkManager.wifi.scan" ||
	     action.id == "org.freedesktop.NetworkManager.network-control" ||
	     action.id == "org.freedesktop.NetworkManager.settings.modify.own")) {
		return polkit.Result.YES;
	}
	if (action.id == "org.freedesktop.systemd1.manage-units" &&
	    action.lookup("unit") == "picouch-update.service" &&
	    action.lookup("verb") == "start" &&
	    subject.user == "$PICOUCH_USER") {
		return polkit.Result.YES;
	}
});
EOF
systemctl daemon-reload

log "Configuring auto-login (greetd)"
SESSION_ENV=""
if systemd-detect-virt --quiet --vm; then
	# QEMU's GTK display draws virtio-gpu hardware cursors upside down; render it in software instead.
	SESSION_ENV="env WLR_NO_HARDWARE_CURSORS=1 "
fi
write_session_file /etc/greetd/config.toml <<EOF
[terminal]
vt = 7

# The kiosk session is the default session, so greetd relaunches it whenever it exits.
# sway logs to the journal (journalctl -t sway); touch /etc/picouch/debug for detail.
[default_session]
command = "sh -c 'exec systemd-cat -t sway ${SESSION_ENV}sway \$(test -e /etc/picouch/debug && echo -d) --config /etc/picouch/sway.conf'"
user = "$PICOUCH_USER"
EOF
systemctl set-default graphical.target >/dev/null
systemctl enable greetd.service >/dev/null 2>&1
# Getty on tty1 is not needed on an appliance and competes for the console.
systemctl disable getty@tty1.service >/dev/null 2>&1 || true

# Create as the user so parent directories (~/.local, ~/.local/share) aren't owned by root.
chown "$PICOUCH_USER:" "$USER_HOME/.local" "$USER_HOME/.local/share" 2>/dev/null || true
runuser -u "$PICOUCH_USER" -- mkdir -p "$USER_HOME/.local/share/picouch"

log "Starting PiCouch"
if loginctl show-user "$PICOUCH_USER" >/dev/null 2>&1; then
	# Audio is installed while the user's session may already be running, which won't start
	# PipeWire by itself. mpv must let go of the HDMI device for WirePlumber to pick it up.
	systemctl --user -M "$PICOUCH_USER@" stop picouchd.service || true
	systemctl --user -M "$PICOUCH_USER@" start pipewire.socket pipewire-pulse.socket || true
	if [ "$AUDIO_CHANGED" = 1 ]; then
		systemctl --user -M "$PICOUCH_USER@" restart wireplumber.service || true
	else
		systemctl --user -M "$PICOUCH_USER@" start wireplumber.service || true
	fi
fi
if [ "$SESSION_CHANGED" = 1 ] || ! loginctl show-user "$PICOUCH_USER" >/dev/null 2>&1; then
	# Stop the services first: they outlive sway and would keep the old session's environment.
	# The new session starts them again.
	if loginctl show-user "$PICOUCH_USER" >/dev/null 2>&1; then
		systemctl --user -M "$PICOUCH_USER@" daemon-reload || true
		systemctl --user -M "$PICOUCH_USER@" stop picouchd.service picouch-shell.service || true
	fi
	systemctl restart greetd
else
	# Only units or binaries changed: restart the services inside the running session.
	systemctl --user -M "$PICOUCH_USER@" daemon-reload
	systemctl --user -M "$PICOUCH_USER@" restart picouchd.service picouch-shell.service
fi
log "Done. PiCouch is running on http://$(hostname -I | awk '{print $1}'):8099/"
