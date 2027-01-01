#!/usr/bin/env bash
#
# Agent Task API 入站鉴权 / 状态码验收脚本（2027-01-02）
#
# 用法：
#   ./scripts/acceptance/test_task_api_auth.sh
#   ./scripts/acceptance/test_task_api_auth.sh --rebuild
#   NEOAGENT_BIN=/path/to/neoAgent ./scripts/acceptance/test_task_api_auth.sh
#
# 说明：
# - 自动创建临时配置、临时监听端口、临时运行目录；退出时清理 Agent 进程和临时文件；
# - 使用 --config 指向临时 config.yaml（NEOAGENT_CONFIG_PATH 仍作为兼容入口）；
# - 临时配置里会禁用 agent.auto_register，不依赖 Master/MySQL/Redis；
# - 只做本地 HTTP 验收；不启用 TLS，仅用于受信环境；
# - 若 bin/neoAgent 不存在、源码比二进制新，或传入 --rebuild，会先执行 go build。
#
# 依赖：bash、curl、python3（用于生成临时 YAML 和选择空闲端口）。

set -u
set -o pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
MASTER_KEY="acceptance-master-key-0123456789"
MONITOR_KEY="acceptance-monitor-key-0123456789"
REBUILD=0
BIN="${NEOAGENT_BIN:-$ROOT_DIR/bin/neoAgent}"
TMP_DIR=""
AGENT_PID=""
PASS=0
FAIL=0

usage() {
  sed -n '1,22p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

for arg in "$@"; do
  case "$arg" in
    --rebuild) REBUILD=1 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "未知参数: $arg（使用 --help 查看用法）" >&2; exit 2 ;;
  esac
done

command -v curl >/dev/null 2>&1 || { echo "缺少 curl，无法执行 HTTP 验收" >&2; exit 1; }
command -v python3 >/dev/null 2>&1 || { echo "缺少 python3，无法生成临时配置/选择端口" >&2; exit 1; }

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/neoagent-acceptance.XXXXXX")" || exit 1

stop_agent() {
  if [[ -n "$AGENT_PID" ]]; then
    kill "$AGENT_PID" 2>/dev/null || true
    wait "$AGENT_PID" 2>/dev/null || true
    AGENT_PID=""
  fi
}

cleanup() {
  stop_agent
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
  else
    if [[ -n "$(find "$ROOT_DIR/cmd" "$ROOT_DIR/internal" -name '*.go' -newer "$BIN" -print -quit 2>/dev/null)" ]]; then
      need_build=1
    fi
  fi
  if [[ "$need_build" -eq 1 ]]; then
    echo "==> 构建 neoAgent: $BIN"
    (cd "$ROOT_DIR" && mkdir -p bin && CGO_ENABLED=0 go build -o "$BIN" ./cmd/agent) || {
      echo "构建失败，中止验收" >&2
      exit 1
    }
  fi
}

free_port() {
  python3 - <<'PY'
import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()
PY
}

# write_config <src config> <dest file> <port> <with_auth:0|1>
write_config() {
  local src="$1" dst="$2" port="$3" with_auth="$4"
  MASTER_KEY="$MASTER_KEY" MONITOR_KEY="$MONITOR_KEY" \
    python3 - "$src" "$dst" "$port" "$with_auth" <<'PY'
import os
import re
import sys

src, dst, port, with_auth = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4] == "1"
master_key = os.environ["MASTER_KEY"]
monitor_key = os.environ["MONITOR_KEY"]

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
    # 不存在时插入到 section 标题后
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

auth_keys = ["    keys: []\n"]
if with_auth:
    auth_keys = [
        "    keys:\n",
        '      - id: "master"\n',
        f'        key: "{master_key}"\n',
        '        scopes: ["task:read", "task:control"]\n',
        '      - id: "monitor"\n',
        f'        key: "{monitor_key}"\n',
        '        scopes: ["task:read"]\n',
    ]
set_inbound_auth_keys(auth_keys)

with open(dst, "w", encoding="utf-8") as f:
    f.write("".join(lines))
PY
}

# start_agent <config dir> <port> <log file>
start_agent() {
  local cfg_dir="$1" port="$2" log_file="$3"
  local run_dir="$TMP_DIR/run-$port"
  mkdir -p "$run_dir"

  # 清除可能影响临时配置的环境变量，只保留本次配置目录
  (cd "$run_dir" && exec env \
    -u NEOAGENT_ENV \
    -u NEOAGENT_SERVER_PORT \
    -u NEOAGENT_SERVER_HOST \
    -u NEOAGENT_SERVER_ADVERTISE_HOST \
    -u NEOAGENT_CONFIG_PATH \
    "$BIN" server --config "$cfg_dir/config.yaml") >"$log_file" 2>&1 &
  AGENT_PID=$!

  local url="http://127.0.0.1:$port/health"
  local code=""
  local i
  for i in $(seq 1 100); do
    if ! kill -0 "$AGENT_PID" 2>/dev/null; then
      echo "Agent 启动失败，日志最后 60 行：" >&2
      tail -n 60 "$log_file" >&2 || true
      AGENT_PID=""
      return 1
    fi
    code="$(curl -sS --noproxy '*' --max-time 1 -o /dev/null -w '%{http_code}' "$url" 2>/dev/null || true)"
    if [[ "$code" == "200" ]]; then
      echo "Agent 已就绪: $url (pid=$AGENT_PID)"
      return 0
    fi
    sleep 0.2
  done
  echo "等待 Agent HTTP 就绪超时: $url，日志最后 60 行：" >&2
  tail -n 60 "$log_file" >&2 || true
  return 1
}

# assert_http <desc> <method> <url> <expected code> [api key] [json body] [expected body substring] [extra header]
STEP=0
assert_http() {
  local desc="$1" method="$2" url="$3" expected="$4"
  local key="${5:-}" body="${6:-}" needle="${7:-}" extra_header="${8:-}"
  local body_file="$TMP_DIR/last-body.txt"
  local err_file="$TMP_DIR/last-curl.err"
  local args=(-sS --noproxy '*' --max-time 5 -o "$body_file" -w '%{http_code}' -X "$method")
  if [[ -n "$key" ]]; then
    args+=(-H "X-API-Key: $key")
  fi
  if [[ -n "$extra_header" ]]; then
    args+=(-H "$extra_header")
  fi
  if [[ -n "$body" ]]; then
    args+=(-H 'Content-Type: application/json' -d "$body")
  fi

  STEP=$((STEP + 1))
  echo
  echo "---- [步骤 $STEP] $desc ----"
  echo "预期: HTTP $expected${needle:+，响应包含 $needle}"
  echo "请求: $method $url"

  # 打印请求头（脚本中的测试 Key 做脱敏展示）
  if [[ -n "$key" ]]; then
    case "$key" in
      "$MASTER_KEY") echo "请求头 X-API-Key: <master-inbound-api-key>" ;;
      "$MONITOR_KEY") echo "请求头 X-API-Key: <monitor-inbound-api-key>" ;;
      *) echo "请求头 X-API-Key: $key" ;;
    esac
  fi
  if [[ -n "$extra_header" ]]; then
    local shown_extra
    shown_extra="$(printf '%s' "$extra_header" | sed "s|$MASTER_KEY|<master-inbound-api-key>|g; s|$MONITOR_KEY|<monitor-inbound-api-key>|g")"
    echo "请求头 $shown_extra"
  fi
  if [[ -n "$body" ]]; then
    echo "请求头 Content-Type: application/json"
    echo "请求体: $body"
  else
    echo "请求体: (无)"
  fi

  local code=""
  if ! code="$(curl "${args[@]}" "$url" 2>"$err_file")"; then
    echo "响应: curl 请求失败: $(cat "$err_file" 2>/dev/null || true)" >&2
    echo "结果: FAIL"
    FAIL=$((FAIL + 1))
    return
  fi

  echo "响应状态码: $code"
  if [[ -s "$body_file" ]]; then
    echo "响应体:"
    sed 's/^/    /' "$body_file"
    echo
  else
    echo "响应体: (空)"
  fi

  if [[ "$code" != "$expected" ]]; then
    echo "结果: FAIL（期望 HTTP $expected，实际 HTTP $code）" >&2
    FAIL=$((FAIL + 1))
    return
  fi
  if [[ -n "$needle" ]] && ! grep -Fq -- "$needle" "$body_file"; then
    echo "结果: FAIL（响应体缺少关键内容 '$needle'）" >&2
    FAIL=$((FAIL + 1))
    return
  fi

  echo "结果: PASS"
  PASS=$((PASS + 1))
}

run_unconfigured_case() {
  local port cfg_dir log_file
  port="$(free_port)"
  cfg_dir="$TMP_DIR/noauth"
  log_file="$TMP_DIR/agent-noauth.log"
  mkdir -p "$cfg_dir"
  write_config "$ROOT_DIR/configs/config.yaml" "$cfg_dir/config.yaml" "$port" 0

  echo
  echo "==> 用例组：未配置入站鉴权（期望 503）"
  start_agent "$cfg_dir" "$port" "$log_file" || return 1

  assert_http "未配置鉴权 GET /task/list → 503" GET \
    "http://127.0.0.1:$port/api/v1/task/list" 503 "" "" "未配置入站鉴权"
  stop_agent
}

run_configured_case() {
  local port cfg_dir log_file base
  port="$(free_port)"
  cfg_dir="$TMP_DIR/auth"
  log_file="$TMP_DIR/agent-auth.log"
  mkdir -p "$cfg_dir"
  write_config "$ROOT_DIR/configs/config.yaml" "$cfg_dir/config.yaml" "$port" 1
  base="http://127.0.0.1:$port"

  echo
  echo "==> 用例组：已配置入站鉴权（Master/只读 Key/状态码）"
  start_agent "$cfg_dir" "$port" "$log_file" || return 1

  assert_http "无 Key GET /task/list → 401" GET "$base/api/v1/task/list" 401
  assert_http "错误 Key GET /task/list → 401" GET "$base/api/v1/task/list" 401 "wrong-key"
  assert_http "Authorization Bearer 不作为入口 → 401" GET "$base/api/v1/task/list" 401 "" "" "" \
    "Authorization: Bearer $MASTER_KEY"

  assert_http "monitor Key GET /task/list → 200" GET "$base/api/v1/task/list" 200 "$MONITOR_KEY" "" '"tasks"'
  assert_http "master Key GET /task/list → 200" GET "$base/api/v1/task/list" 200 "$MASTER_KEY" "" '"tasks"'

  assert_http "monitor Key POST /task/stop → 403（缺 task:control）" POST "$base/api/v1/task/stop" 403 \
    "$MONITOR_KEY" '{"task_id":"not-exist"}' "missing required scope"

  assert_http "master Key GET 不存在的任务 → 404" GET "$base/api/v1/task/not-exist" 404 \
    "$MASTER_KEY" "" "任务不存在"
  assert_http "master Key GET 不存在的任务状态 → 404" GET "$base/api/v1/task/not-exist/status" 404 \
    "$MASTER_KEY" "" "任务不存在"
  assert_http "master Key POST /task/stop 不存在任务 → 404" POST "$base/api/v1/task/stop" 404 \
    "$MASTER_KEY" '{"task_id":"not-exist"}' "任务不存在"

  assert_http "master Key POST /task/create → 501 + 待实现" POST "$base/api/v1/task/create" 501 \
    "$MASTER_KEY" '{}' "待实现"
  assert_http "master Key GET /task/not-exist/result → 501 + 待实现" GET "$base/api/v1/task/not-exist/result" 501 \
    "$MASTER_KEY" "" "待实现"
  assert_http "master Key GET /task/not-exist/logs → 501 + 待实现" GET "$base/api/v1/task/not-exist/logs" 501 \
    "$MASTER_KEY" "" "待实现"
  assert_http "master Key GET /task/not-exist/progress → 501 + 待实现" GET "$base/api/v1/task/not-exist/progress" 501 \
    "$MASTER_KEY" "" "待实现"

  stop_agent
}

main() {
  echo "==> Agent Task API 入站鉴权验收"
  echo "仓库: $ROOT_DIR"
  build_if_needed

  run_unconfigured_case || { echo "未配置鉴权用例组启动失败" >&2; exit 1; }
  run_configured_case || { echo "已配置鉴权用例组启动失败" >&2; exit 1; }

  echo
  echo "==> 验收结果: PASS=$PASS FAIL=$FAIL"
  if [[ "$FAIL" -ne 0 ]]; then
    echo "存在失败项，请查看上面的 FAIL 详情；临时目录已清理。" >&2
    exit 1
  fi
  echo "全部通过。"
}

main "$@"
