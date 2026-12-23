#!/bin/sh
#
# start.sh
#
# The X server KasmVNC is, a window manager, the forward that lets the private
# network reach Brave's DevTools port, and Brave. The container stops when the
# X server does, and Brave comes back if its last window is closed.
#

set -eu

export DISPLAY=:1
size=1280x800

# The policy directory is a tmpfs, since the resolver's address carries a token
# that only exists at run time. Secure mode never falls back to another resolver.
cp /etc/browser/policies.json /etc/brave/policies/managed/orchard.json
if [ -n "${DNS_TOKEN:-}" ]; then
	printf '{"DnsOverHttpsMode": "secure", "DnsOverHttpsTemplates": "https://dns.bythewood.me/q/%s{?dns}"}\n' \
		"$DNS_TOKEN" > /etc/brave/policies/managed/dns.json
fi
rm -f /tmp/.X1-lock /tmp/.X11-unix/X1

# No password and no TLS here, since the page in front checks the orchard
# session and nothing else is on this network. publicIP stops the STUN lookup.
Xkasmvnc :1 -geometry "$size" -depth 24 \
	-interface 0.0.0.0 -websocketPort 8000 -httpd /usr/share/kasmvnc/www \
	-DisableBasicAuth 1 -SecurityTypes None -sslOnly 0 -AlwaysShared \
	-publicIP 127.0.0.1 -FrameRate 30 &
x=$!

until [ -S /tmp/.X11-unix/X1 ]; do
	kill -0 "$x" 2>/dev/null || exit 1
	sleep 0.2
done

openbox --config-file /etc/browser/rc.xml &

# The screen takes the size of whoever is watching and keeps it after they
# leave, so put it back once nothing is connected to the viewer's port (1F40).
while sleep 15; do
	grep -q ':1F40 [0-9A-F]*:[0-9A-F]* 01 ' /proc/net/tcp && continue
	xrandr | grep -q "current ${size%x*} x ${size#*x}," || xrandr -s "$size" || true
done &

# Brave only listens for DevTools on loopback, whatever address it's given.
socat TCP-LISTEN:9223,fork,reuseaddr TCP:127.0.0.1:9222 &

# A stop reaches this script and not Brave, so ask its oldest process, the
# browser itself, to quit and wait while it writes the profile out.
stop() {
	pkill -TERM -o -x brave || true
	wait "$b" 2>/dev/null || true
	kill "$x" 2>/dev/null || true
	exit 0
}
trap stop TERM INT

# There's no policy for the sidebar button, so a new profile starts with it off.
if [ ! -f /data/profile/Default/Preferences ]; then
	mkdir -p /data/profile/Default
	echo '{"brave":{"show_side_panel_button":false}}' > /data/profile/Default/Preferences
fi

while kill -0 "$x" 2>/dev/null; do
	# A lock left by the last container names a host that's gone.
	rm -f /data/profile/Singleton*
	# Brave marks a quit on SIGTERM as a crash too, so say the last exit was clean.
	if [ -f /data/profile/Default/Preferences ]; then
		sed -i 's/"exit_type":"[^"]*"/"exit_type":"Normal"/; s/"exited_cleanly":false/"exited_cleanly":true/' \
			/data/profile/Default/Preferences
	fi
	brave-browser --user-data-dir=/data/profile \
		--remote-debugging-port=9222 \
		--no-first-run --no-default-browser-check --password-store=basic \
		--force-dark-mode --hide-crash-restore-bubble \
		about:blank &
	b=$!
	wait "$b" || true
	sleep 1
done
