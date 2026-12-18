#!/bin/sh
set -eu

if [ "$(id -u)" -ne 0 ]; then
  echo "This installer must run as root (for example via sudo)." >&2
  exit 1
fi

USER_NAME=${DJI4SIM_USER:-apple}
USER_HOME=$(dscl . -read "/Users/${USER_NAME}" NFSHomeDirectory 2>/dev/null | awk '{print $2}')
if [ -z "${USER_HOME}" ]; then
  USER_HOME="/Users/${USER_NAME}"
fi
UID_NUM=$(id -u "${USER_NAME}")
SOURCE_DIR=${DJI4SIM_SOURCE_DIR:-"${USER_HOME}/.local/libexec/dji4sim"}
INSTALL_DIR=/usr/local/libexec/dji4sim
PLIST=/Library/LaunchDaemons/com.dji4sim.client.plist
USER_PLIST="${USER_HOME}/Library/LaunchAgents/com.dji4sim.client.plist"
LABEL=com.dji4sim.client

if [ ! -x "${SOURCE_DIR}/bin/dji4sim" ]; then
  echo "Application payload not found at ${SOURCE_DIR}/bin/dji4sim" >&2
  exit 1
fi

echo "Stopping existing DJI4SIM services..."
launchctl bootout "system/${LABEL}" 2>/dev/null || true
if [ -f "${USER_PLIST}" ]; then
  mv -f "${USER_PLIST}" "${USER_PLIST}.disabled" || true
fi
launchctl asuser "${UID_NUM}" launchctl bootout "gui/${UID_NUM}/${LABEL}" 2>/dev/null || true
launchctl bootout "gui/${UID_NUM}/${LABEL}" 2>/dev/null || true
for pid in $(pgrep -f "${USER_HOME}/.local/libexec/dji4sim/bin/dji4sim -listen 127.0.0.1:7575" 2>/dev/null || true); do
  kill -TERM "${pid}" 2>/dev/null || true
done
sleep 1

for attempt in 1 2 3 4 5 6 7 8 9 10; do
  if ! /usr/sbin/lsof -nP -iTCP:7575 -sTCP:LISTEN >/dev/null 2>&1; then
    break
  fi
  sleep 0.5
done
if /usr/sbin/lsof -nP -iTCP:7575 -sTCP:LISTEN >/dev/null 2>&1; then
  echo "Port 7575 is still in use; refusing to install the privileged service." >&2
  /usr/sbin/lsof -nP -iTCP:7575 -sTCP:LISTEN >&2 || true
  exit 1
fi

echo "Installing root-owned application copy to ${INSTALL_DIR}..."
rm -rf "${INSTALL_DIR}"
mkdir -p "${INSTALL_DIR}"
ditto "${SOURCE_DIR}" "${INSTALL_DIR}"
chown -R root:wheel "${INSTALL_DIR}"
chmod -R go-w "${INSTALL_DIR}"
chmod 755 "${INSTALL_DIR}/dji4sim" "${INSTALL_DIR}/bin/dji4sim"

mkdir -p "${USER_HOME}/Library/Logs/DJI4SIM"
cat >"${PLIST}" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>${LABEL}</string>
	<key>ProgramArguments</key>
	<array>
		<string>${INSTALL_DIR}/dji4sim</string>
		<string>start</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>HOME</key>
		<string>${USER_HOME}</string>
		<key>DJI4SIM_NO_OPEN</key>
		<string>1</string>
		<key>PATH</key>
		<string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
	</dict>
	<key>WorkingDirectory</key>
	<string>${USER_HOME}</string>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>10</integer>
	<key>StandardOutPath</key>
	<string>${USER_HOME}/Library/Logs/DJI4SIM/root-daemon.out.log</string>
	<key>StandardErrorPath</key>
	<string>${USER_HOME}/Library/Logs/DJI4SIM/root-daemon.err.log</string>
</dict>
</plist>
EOF
chown root:wheel "${PLIST}"
chmod 644 "${PLIST}"

launchctl enable "system/${LABEL}"
launchctl bootstrap system "${PLIST}"

ready=0
for attempt in $(seq 1 60); do
  if /usr/bin/curl -fsS --max-time 1 http://127.0.0.1:7575/api/health >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 0.5
done
if [ "${ready}" -ne 1 ]; then
  echo "Privileged service did not become ready; see ${USER_HOME}/Library/Logs/DJI4SIM/root-daemon.err.log" >&2
  exit 1
fi

echo "DJI4SIM privileged service installed and running."
echo "TUN mode now has the privileges it needs; manage updates with:"
echo "  sudo launchctl kickstart -k system/${LABEL}"
echo "  sudo launchctl bootout system/${LABEL}"
