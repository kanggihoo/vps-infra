#!/usr/bin/env bash
# VPS에서 배포 계정으로 한 번 실행한다. Tailscale IP가 바뀌면 다시 실행한다.
set -euo pipefail
# 기존 서버와의 호환성을 위해 두 저장소가 사용하는 vps-info-ssh 유닛 이름을 유지한다.
cd "$(dirname "$0")"
ip=$(tailscale ip -4)
if ! [[ "$ip" =~ ^100\.(6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])(\.(0|[1-9][0-9]?|1[0-9]{2}|2[0-4][0-9]|25[0-5])){2}$ ]]; then
  echo 'Tailscale IPv4 주소 하나가 필요합니다.' >&2
  exit 1
fi
if [[ $(loginctl show-user "$(id -un)" -p Linger --value) != yes ]]; then
  echo '로그아웃 후에도 동작하도록 먼저 사용자 linger를 활성화하세요.' >&2
  exit 1
fi
test -x /usr/lib/systemd/systemd-socket-proxyd
units="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
mkdir -p "$units"
sed "s/@TAILSCALE_IPV4@/$ip/" vps-info-ssh.socket.in > "$units/vps-info-ssh.socket"
install -m 644 vps-info-ssh.service "$units/vps-info-ssh.service"
systemd-analyze --user verify "$units/vps-info-ssh."{socket,service}
systemctl --user daemon-reload
systemctl --user enable vps-info-ssh.socket
systemctl --user restart vps-info-ssh.socket
systemctl --user is-active vps-info-ssh.socket
