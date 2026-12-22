#!/bin/bash
# Development only: give the VM a pretend TV on a virtual HDMI-CEC bus.
#
# The vivid test driver provides two linked CEC adapters: /dev/cec0 behind its
# HDMI input (the TV, emulated by cec-follower) and /dev/cec1 behind its HDMI
# output (PiCouch). Run inside the VM: sudo bash fake-tv.sh
# Then press TV remote buttons with e.g.
#   cec-ctl -d0 -t4 --user-control-pressed ui-cmd=down --user-control-released
set -euo pipefail

if [ "$(id -u)" != 0 ]; then
	echo "run as root" >&2
	exit 1
fi
command -v cec-follower >/dev/null || apt-get install -y -q v4l-utils

if [ ! -e /sys/module/vivid ]; then
	modprobe vivid n_devs=1 node_types=0x101 num_inputs=1 input_types=0x3 num_outputs=1 output_types=0x1
fi
cap=$(grep -l vivid-000-vid-cap /sys/class/video4linux/video*/name | head -1)
cap=/dev/$(basename "$(dirname "$cap")")
v4l2-ctl -d "$cap" -c hdmi_000_0_is_connected_to=2
v4l2-ctl -d "$cap" --set-edid=type=hdmi >/dev/null

adapter() {
	local d
	for d in /dev/cec*; do
		if cec-ctl -d "$d" 2>/dev/null | grep "Adapter Name" | grep -q "$1"; then
			echo "$d"
			return
		fi
	done
}
tv=$(adapter vid-cap)
out=$(adapter vid-out)
cec-ctl -d "$tv" --tv -o "Fake TV" >/dev/null
pkill -x cec-follower || true
setsid cec-follower -d "$tv" >/var/log/fake-tv.log 2>&1 </dev/null &

echo "PICOUCHD_ARGS=--cec=$out" >/etc/picouch/picouchd.env
loginctl list-users --no-legend | awk '{print $2}' | while read -r u; do
	systemctl --user -M "$u@" restart picouchd.service 2>/dev/null || true
done
echo "Fake TV on $tv; PiCouch uses $out."
