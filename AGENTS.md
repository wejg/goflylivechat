# GoFlyLiveChat 项目协作约定

## 项目与工作方式

本项目是 GoFly 在线客服系统。Go 版本见 `go.mod`，后端使用 Gin、GORM 和 MySQL/MariaDB，网页使用 Vue 2、Element UI 和服务端 HTML 模板。先阅读当前任务涉及的代码、调用方和测试，再选择最小完整改动；不要把本文当作代码现状的替代品。

- `router/` 定义页面和 API 路由，`controller/` 处理请求，`models/` 负责数据访问和迁移。
- `middleware/` 处理身份、权限和上传保护，`ws/` 负责实时连接，`common/` 存放配置、服务时间和客服 FAQ。
- `static/templates/` 包含客服后台、访客聊天和设置页面，`static/js/chat-window.js` 负责聊天记录窗口。相关前端测试在 `tests/`。
- `cmd/` 是启动入口，`scripts/` 存放部署脚本，`docs/app-chat-integration.md` 描述 App 接入。历史报告可能过时，以当前代码和实测为准。

开始修改前检查 `git status --short`，保留已有未提交改动。仅分析时不改文件。修复问题要检查相关调用方，新增行为要覆盖关键成功、失败和边界场景。

## 本地启动

在项目根目录运行 `go run . server`，默认监听 8081。启动需要可用数据库；连接配置由 `config/mysql.json` 和 `GOFLY_DB_*` 环境变量决定，环境变量优先。首次创建隔离测试库的步骤见 `docs/app-chat-integration.md`。`import.sql` 包含删表语句，只能用于确认为空的一次性数据库。生产安装和运行以部署脚本及 `readme.md` 为准。

## 聊天与数据

- 所有有效客服账号共享在线访客、最近访客、聊天记录、会话附件和客服侧未读状态。不同客服可以同时回复同一访客，无需转接。记录实际回复人，只有发送者接收自己的客户端回执。访客仍只能访问自己的会话。
- App 新会话使用 `GOFLY_APP_DEFAULT_AGENT`（默认 `agent`），已有会话沿用 `visitor.to_id`。保留接入账号和原始路由，其他客服回复后访客仍应能继续发言。任一客服在线即视为团队在线。
- 新增客服使用管理员的“设置 → 添加客服”，保持公开注册关闭。新增账号会获得全部历史会话访问权，仅在用户授权时开通。验证普通客服没有管理权限，不在聊天或仓库中保存明文密码。

- 保留历史聊天、附件和会话归属。不要在已有数据库上执行 `import.sql`、清库或删除数据卷。数据库结构调整须兼顾已有部署，检查 `models/migrate.go`、初始化路径及回滚风险。
- 修改消息发送或重试时，保留 `client_message_id` 幂等性，覆盖响应丢失、重复回执、断线重连和会话切换，避免重复入库或消息显示到错误会话。
- 区分访客和客服的消息方向，任一客服已读后同步团队未读数，只确认已展示消息的边界，保留后续消息的未读状态。一键已读、隐藏页面和失败重试都需要回归验证。
- 历史消息分页须保留顺序、游标和旧客户端兼容性。注意 `message` 与 `visitor` 的字符集可能不同，修改关联查询时检查执行计划及旧数据读取。
- 涉及 App 访客身份、WebSocket、附件或推送时，同时检查鉴权和归属，参考 `docs/app-chat-integration.md`，不要把访客 ID 当成身份凭证。

## 验证

根据改动运行相关测试，再按需要运行完整检查：

```bash
go test ./...
node --test tests/*.test.js
python3 -m unittest discover -s tests -p 'deploy_linux_test.py' -v
git diff --check
```

部分 Go 集成测试仅在 `GOFLY_TEST_DB=1` 时运行，并会写入和清理数据库。数据库连接在包初始化时建立；运行任何 Go 测试前先确认 `GOFLY_DB_*`、`config/mysql.json` 指向安全环境。需要数据库的测试只使用一次性隔离库，按 `docs/app-chat-integration.md` 准备，绝不能指向生产库。报告跳过的测试、未验证的场景和实际测试环境。涉及界面或聊天交互时，补充浏览器验证；压测先阅读 `tests/load/README.md`，仅使用隔离环境。

## 文档查询

涉及库、框架、SDK、API、命令行工具或云服务的用法、配置、迁移和相关问题时，先使用 Context7 查询当前文档。先通过 `resolve-library-id` 查找匹配项目，再通过 `query-docs` 按具体问题查询。用户提供精确的 `/org/project` ID 时可直接查询。纯重构、与库或平台 API 无关的代码审查及通用编程概念不需要查询。

选择匹配时考虑名称、用途、来源和版本。不同主题分别查询，版本由用户指定时优先查询对应版本。Context7 不可用时说明未核实的文档范围。

## 确认与复核

同一任务中，已获授权且范围、风险均未变化的步骤直接继续，复用已有决定，不重复确认。仅分析时不改动。保留项目审批、重大设计确认、真实外发、付款、生产变更、破坏性操作的授权要求及独立复核。

## 部署 GoFlyLiveChat

用户明确要求部署时，先读本文件、`scripts/deploy-linux.sh`、`scripts/install-linux.sh` 和 `readme.md` 的“一键安装到 Linux 服务器”。使用本项目脚本。`go-home-deploy` 属于另一个项目。下列流程用于更新已有生产实例，首次安装另按安装说明执行。

### 1. 核对范围和环境

- 从项目根目录检查 `git status --short`、`git diff`、`git diff --cached` 和未跟踪文件。脚本构建当前工作区，包含未提交的文件。核对改动与授权范围，保留用户改动，运行相关测试和 `git diff --check`。
- 核对本机 Docker、Buildx、SSH 和实际生效的部署目标。检查脚本默认值、环境变量及可选的 `scripts/deploy.env` 或 `DEPLOY_CONFIG`。默认远端目录为 `/opt/goflylivechat`，当前公网入口为 `https://chat.weiyingchuanlian.com/login`。不要在文档、日志或回复中输出凭证、令牌、聊天正文或完整环境配置。
- 比较本机和远端 `.env` 的校验值，若不同，逐项核对变更且只报告键名。已有数据库密码必须一致。检查允许来源、App 默认客服、共享网络和后端地址。涉及 App 后端变更时按 `docs/app-chat-integration.md` 核对发布顺序，先确保依赖的后端可用。
- 核对现有有效客服账号是否均应访问共享会话，尤其是旧版开放注册时创建的账号。已确认且没有变化的账号不重复询问。

### 2. 在远端备份并验证

脚本只自动备份上一份环境配置。更新前在目标服务器的 Bash 中运行以下检查，按实际部署目录调整。使用同一会话保留函数和变量。先确认应用和数据库健康、磁盘空间足够、安装锁与数据卷存在。记录消息数、最大消息 ID、访客数、附件记录数及文件数。

```bash
set -euo pipefail
umask 077
cd /opt/goflylivechat
compose() { docker compose -p goflylivechat --env-file .env -f docker-compose.yml -f compose.production.yml "$@"; }
chat_sql() {
  compose exec -T db sh -c 'MYSQL_PWD="$MARIADB_PASSWORD" exec mariadb -u "$MARIADB_USER" "$MARIADB_DATABASE" --batch --skip-column-names'
}
chat_status() {
  compose ps
  docker inspect "$(compose ps -q app)" "$(compose ps -q db)" --format '{{.Image}} {{range .Mounts}}{{.Name}} {{end}}'
  compose exec -T app sh -c 'test -f "$GOFLY_INSTALL_LOCK" && find /app/static/upload /app/static/avatars -type f | wc -l' </dev/null
  chat_sql <<'SQL'
SELECT COUNT(*), MAX(id) FROM message;
SELECT COUNT(*), MAX(id) FROM visitor;
SELECT COUNT(*) FROM private_upload;
SELECT id, name FROM user WHERE deleted_at IS NULL ORDER BY id;
SQL
}
df -h .
chat_status
```

检查通过后，在同一远端会话为本次发布保留独立备份和旧镜像。任何备份或校验失败都应先排查并修复，再继续发布。

```bash
stamp=$(date -u +%Y%m%dT%H%M%SZ)
backup="$PWD/backups/$stamp"
mkdir -p backups
mkdir -m 700 "$backup"
cp .env docker-compose.yml compose.production.yml scripts/install-linux.sh "$backup/"
old_image=$(docker inspect -f '{{.Image}}' "$(compose ps -q app)")
docker tag "$old_image" "goflylivechat:before-$stamp"
test "$(docker image inspect -f '{{.Id}}' "goflylivechat:before-$stamp")" = "$old_image"
compose exec -T db sh -c 'MYSQL_PWD="$MARIADB_PASSWORD" exec mariadb-dump --single-transaction --quick --hex-blob --skip-lock-tables --no-tablespaces -u "$MARIADB_USER" "$MARIADB_DATABASE"' </dev/null | gzip > "$backup/database.sql.gz"
compose exec -T app sh -c 'tar czf - "$GOFLY_INSTALL_LOCK" /app/static/upload /app/static/avatars' </dev/null > "$backup/files.tar.gz"
(
  cd "$backup"
  gzip -t database.sql.gz
  gzip -dc database.sql.gz | awk '/^CREATE TABLE `message`/{m++} /^CREATE TABLE `visitor`/{v++} /^-- Dump completed/{d++} END{exit !(m && v && d)}'
  tar tzf files.tar.gz | grep -E '(^|/)install[.]lock$'
  sha256sum database.sql.gz files.tar.gz .env docker-compose.yml compose.production.yml install-linux.sh > SHA256SUMS
  sha256sum -c SHA256SUMS
)
echo "$backup"
```

### 3. 在本机项目根目录发布

```bash
set -o pipefail
bash scripts/deploy-linux.sh 2>&1 | sed '/初始密码/d'
```

脚本先上传 Compose 文件并校验、替换远端 `.env`，再构建、上传镜像并等待健康检查。即使构建失败，远端配置也可能已更新。应用容器重建可能短暂中断聊天连接。不要额外执行停库、清卷或导入操作。只展示经过脱敏的必要日志。

### 4. 验收与故障处理

- 在远端重新运行 `chat_status`，确认 `app` 和 `db` 均为 `healthy`，运行镜像与本机 `goflylivechat:deploy` 的镜像 ID 一致，安装锁、数据库卷、上传与头像卷仍在。核对数据库和文件指标。有新增消息时，用部署前最大 ID 作为上界复核旧消息数量。数量一致不能证明逐条完整。
- 从公网检查 HTTPS 登录页及本次改动的页面。用已授权的账号验证相关功能，避免改变真实未读状态或挤掉在用客服连接。双客服同时回复、访客追问、重连、附件和已读同步优先在隔离环境验证。未经授权不向真实用户发消息。
- 失败时先看容器状态和脱敏日志，定位配置、构建、上传或启动阶段。不要盲目重跑。需要回滚时，先核对授权、旧版与现有数据库的兼容性和备份校验值。按需恢复同一批次的配置和 Compose 文件，将对应的 `goflylivechat:before-$stamp` 重新标记为 `goflylivechat:deploy`，再在远端执行 `compose up -d --no-build --no-deps --pull never --wait --wait-timeout 180 app` 并重新验收。
- 数据恢复需要单独授权和复核，先保护发布后的新增数据。禁止用 `docker compose down -v`、删除安装锁、清库或重导 `import.sql` 排障。
- 最终报告发布结果、备份位置、回滚镜像、健康状态、数据对比、实际验证范围及未验证项。不要把本地测试描述为生产联调。
