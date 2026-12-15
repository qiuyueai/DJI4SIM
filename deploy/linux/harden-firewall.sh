#!/usr/bin/env bash
set -euo pipefail

if [[ ${EUID:-$(id -u)} -ne 0 ]]; then
  echo "Run this script as root." >&2
  exit 1
fi

if ! command -v ufw >/dev/null 2>&1; then
  echo "ufw is not installed. Install ufw and re-run this script." >&2
  exit 1
fi

SSH_PORT="${SSH_PORT:-22}"
SSH_ALLOW_FROM="${SSH_ALLOW_FROM:-}"

echo ":: Hardening inbound firewall with ufw"
ufw default deny incoming
ufw default allow outgoing

if [[ -n "$SSH_ALLOW_FROM" ]]; then
  ufw allow from "$SSH_ALLOW_FROM" to any port "$SSH_PORT" proto tcp
else
  ufw allow "$SSH_PORT"/tcp
fi

ufw allow 80/tcp
ufw allow 443/tcp
ufw deny 8090/tcp
ufw deny 7890/tcp
ufw deny 9090/tcp
ufw deny 1053/tcp
ufw --force enable
ufw status verbose

echo
echo "Cloud listen must remain 127.0.0.1:8090 behind HTTPS reverse proxy."
echo "For SSH, set SSH_PORT/SSH_ALLOW_FROM before running; whitelist only trusted management sources."
