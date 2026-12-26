#!/bin/sh
# drcom-linux 安装脚本：把二进制装到 /usr/local/bin，配置装到 /etc/drcom，注册 systemd 服务。
# 用法：sudo sh install.sh [二进制路径]
set -eu

BIN_SRC="${1:-$(dirname "$0")/../dist/drcom-linux-amd64}"
BIN_DST=/usr/local/bin/drcom
CFG_DIR=/etc/drcom
CFG=$CFG_DIR/config.json
SVC=/etc/systemd/system/drcom.service
UNIT_SRC="$(dirname "$0")/drcom.service"

if [ ! -f "$BIN_SRC" ]; then
  echo "找不到二进制: $BIN_SRC" >&2
  exit 1
fi
if [ "$(id -u)" -ne 0 ]; then
  echo "需要 root: sudo sh install.sh $BIN_SRC" >&2
  exit 1
fi

install -m 0755 "$BIN_SRC" "$BIN_DST"
mkdir -p "$CFG_DIR"
if [ ! -f "$CFG" ]; then
  "$BIN_DST" init-config "$CFG"
  chmod 600 "$CFG"
  echo "已生成 $CFG —— 请先编辑 username / password / isp_suffix，再启用服务。"
  echo "编辑完成后执行： sudo systemctl enable --now drcom"
  exit 0
fi

install -m 0644 "$UNIT_SRC" "$SVC"
systemctl daemon-reload
systemctl enable --now drcom
echo "已安装并启动 drcom.service，查看日志： journalctl -u drcom -f"
