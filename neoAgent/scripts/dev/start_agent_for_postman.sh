#!/usr/bin/env bash
#
# 一键启动 Agent 服务用于 Postman/本地调试（2027-01-02）
#
# 用法：
#   ./scripts/dev/start_agent_for_postman.sh
#   PORT=8322 ./scripts/dev/start_agent_for_postman.sh
#   ./scripts/dev/start_agent_for_postman.sh --rebuild
#   NEOAGENT_BIN=/path/to/neoAgent ./scripts/dev/start_agent_for_postman.sh
#
# 行为：
# - 临时配置写入临时目录（退出时删除），不改仓库 configs/config.yaml，不提交密钥；
# - 入站鉴权固定使用 API Key: 1234567890（仅本地调试用，权限 task:read + task:control）；
# - server 监听 127.0.0.1/默认端口 8321（可通过 PORT 覆盖）；agent.auto_register=false；
# - 日志输出到终端；按 Ctrl+C 停止 Agent 并清理临时目录；
# - 若 bin/neoAgent 不存在或源码比二进制新，会先执行 go build；--rebuild 强制构建。
#
# 需要：bash、curl、python3；构建时需要 go。
# 注意：本脚本通过 --config 明确指定临时 config.yaml（不再依赖 NEOAGENT_CONFIG_PATH）。
#       本轮未启用 TLS，仅限本机/受信网络调试。

set -u
set -o pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
API_KEY="1234567890"
PORT="${PORT:-8321}"
REBUILD=0
BIN="${NEOAGENT_BIN:-$ROOT_DIR/bin/neoAgent}"
TMP_DIR=""
AGENT_PID=""

usage() {
  sed -n '1,20p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

for arg in "$@"; do
  case "$arg" in
    --rebuild) REBUILD=1 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "未知参数: ${arg}（使用 --help 查看用法）" >&2; exit 2 ;;
  esac
done

command -v curl >/dev/null 2>&1 || { echo "缺少 curl" >&2; exit 1; }
command -v python3 >/dev/null 2>&1 || { echo "缺少 python3（用于生成临时配置和检查端口）" >&2; exit 1; }

case "$PORT" in
  ''|*[!0-9]*) echo "无效的 PORT: $PORT" >&2; exit 2 ;;
esac

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/neoagent-postman.XXXXXX")" || exit 1

cleanup() {
  if [[ -n "$AGENT_PID" ]]; then
    kill "$AGENT_PID" 2>/dev/null || true
    wait "$AGENT_PID" 2>/dev/null || true
    AGENT_PID=""
  fi
  if [[ -n "$TMP_DIR" && -d "$TMP_DIR" ]]; then
    rm -rf "$TMP_DIR" 2>/dev/null || true
  fi
}
trap cleanup EXIT INT TERM

build_if_needed() {
  if [[ -n "${NEOAGENT_BIN:-}" ]]; then
    if [[ ! -x "$BIN" ]]; then
      echo "NEOAGENT_BIN 不存在或不可执行: $BIN" >&2
      exit 1
    fi
    return
  fi
  local need_build="$REBUILD"
  if [[ ! -x "$BIN" ]]; then
    need_build=1
  elif [[ -n "$(find "$ROOT_DIR/cmd" "$ROOT_DIR/internal" -name '*.go' -newer "$BIN" -print -quit 2>/dev/null)" ]]; then
    need_build=1
  fi
  if [[ "$need_build" -eq 1 ]]; then
    echo "==> 构建 neoAgent: $BIN"
    (cd "$ROOT_DIR" && mkdir -p bin && CGO_ENABLED=0 go build -o "$BIN" ./cmd/agent) || {
      echo "构建失败" >&2
      exit 1
    }
  fi
}

check_port_free() {
  python3 - "$PORT" <<'PY'
import socket
import sys

port = int(sys.argv[1])
s = socket.socket()
try:
    s.bind(("127.0.0.1", port))
except OSError as e:
    print(f"端口 {port} 已被占用或不可用: {e}", file=sys.stderr)
    sys.exit(1)
finally:
    s.close()
PY
}

prepare_config() {
  cp "$ROOT_DIR/configs/config.yaml" "$TMP_DIR/src-config.yaml"
  python3 - "$TMP_DIR/src-config.yaml" "$TMP_DIR/config.yaml" "$PORT" "$API_KEY" <<'PY'
import re
import sys

src, dst, port, api_key = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
with open(src, encoding="utf-8") as f:
    lines = f.read().splitlines(keepends=True)


def set_in_section(section, key, value):
    global lines
    in_section = False
    for i, line in enumerate(lines):
        if re.match(r"^" + re.escape(section) + r":\s*", line):
            in_section = True
            continue
        if in_section and line and not line[0].isspace() and not line.lstrip().startswith("#"):
            break
        if in_section:
            m = re.match(r"^(\s*)" + re.escape(key) + r"\s*:", line)
            if m:
                lines[i] = f"{m.group(1)}{key}: {value}\n"
                return
    for i, line in enumerate(lines):
        if re.match(r"^" + re.escape(section) + r":\s*", line):
            lines.insert(i + 1, f"  {key}: {value}\n")
            return
    lines.append(f"{section}:\n  {key}: {value}\n")


def set_inbound_auth_keys(blocks):
    in_middleware = False
    in_auth = False
    for i, line in enumerate(lines):
        if re.match(r"^middleware:\s*$", line):
            in_middleware = True
            continue
        if in_middleware and line.strip() and not line.lstrip().startswith("#") and not line[0].isspace():
            break
        if in_middleware and re.match(r"^\s+inbound_auth:\s*$", line):
            in_auth = True
            continue
        if in_auth:
            m = re.match(r"^(\s+)keys:\s*", line)
            if m:
                key_indent = len(m.group(1))
                j = i + 1
                while j < len(lines):
                    nxt = lines[j]
                    if nxt.strip() == "" or nxt.lstrip().startswith("#"):
                        j += 1
                        continue
                    if len(nxt) - len(nxt.lstrip()) <= key_indent:
                        break
                    j += 1
                lines[i:j] = blocks
                return
            if line.strip() and not line.lstrip().startswith("#"):
                if len(line) - len(line.lstrip()) <= 2:
                    break
    raise SystemExit("middleware.inbound_auth.keys not found in sample config")


set_in_section("server", "host", '"127.0.0.1"')
set_in_section("server", "advertise_host", '"127.0.0.1"')
set_in_section("server", "port", port)
set_in_section("agent", "auto_register", "false")
set_in_section("log", "output", '"stdout"')
set_inbound_auth_keys([
    "    keys:\n",
    '      - id: "dev-debug"\n',
    f'        key: "{api_key}"\n',
    '        scopes: ["task:read", "task:control"]\n',
])

with open(dst, "w", encoding="utf-8") as f:
    f.write("".join(lines))
PY
}

echo "==> 准备本地调试配置（临时目录：${TMP_DIR}）"
build_if_needed
check_port_free || exit 1
prepare_config

mkdir -p "$TMP_DIR/run"
echo "==> 启动 Agent ..."
(cd "$TMP_DIR/run" && exec env \
  -u NEOAGENT_ENV \
  -u NEOAGENT_SERVER_PORT \
  -u NEOAGENT_SERVER_HOST \
  -u NEOAGENT_SERVER_ADVERTISE_HOST \
  -u NEOAGENT_CONFIG_PATH \
  "$BIN" server --config "$TMP_DIR/config.yaml") &
AGENT_PID=$!

READY=0
for i in $(seq 1 100); do
  if ! kill -0 "$AGENT_PID" 2>/dev/null; then
    echo "Agent 启动失败，日志见上方输出" >&2
    exit 1
  fi
  code="$(curl -sS --noproxy '*' --max-time 1 -o /dev/null -w '%{http_code}' "http://127.0.0.1:$PORT/health" 2>/dev/null || true)"
  if [[ "$code" == "200" ]]; then
    READY=1
    break
  fi
  sleep 0.2
done
if [[ "$READY" -ne 1 ]]; then
  echo "等待 Agent HTTP 就绪超时（http://127.0.0.1:$PORT/health）" >&2
  exit 1
fi

echo
echo "============================================================"
echo "Agent 已启动（本地 Postman 调试）"
echo "  Base URL : http://127.0.0.1:$PORT"
echo "  API Key  : $API_KEY"
echo "  Header   : X-API-Key: $API_KEY"
echo "  Scopes   : task:read, task:control"
echo "  Health   : http://127.0.0.1:$PORT/health"
echo "  OpenAPI  : docs/api/AgentTaskAPI.openapi.yaml"
echo
echo "  示例："
echo "    curl -i -H 'X-API-Key: $API_KEY' http://127.0.0.1:$PORT/api/v1/task/list"
echo
echo "按 Ctrl+C 停止 Agent 并清理临时配置。"
echo "============================================================"
echo

wait "$AGENT_PID"
