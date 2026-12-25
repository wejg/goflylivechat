## GOFLY LIVE CHAT
Open-source live chat support system, built for modern customer service

​​Real-time messaging​​ - Instant connection between customers and support teams

Lightning-fast performance​​ - Powered by Golang for high-concurrency handling

### Technical Architecture​

A modern stack built for performance and scalability​
 
- Backend: `gin`, `jwt-go`, `websocket`, `go.uuid`, `gorm`, `cobra`  
- Frontend: `VueJS`, `ElementUI`  
- Database: `MySQL`  

---

### Installation & Usage  

#### 1. Set Up MySQL Database  
- Install and run MySQL (version ≥ 5.5).  
- Create a database:  
```sql
  CREATE DATABASE goflychat CHARSET utf8mb4;
 ```  
*  Configure Database Connection
   Edit mysql.json in the config directory:
```php
{
	"Server":"127.0.0.1",
	"Port":"3306",
	"Database":"goflychat",
	"Username":"goflychat",
	"Password":"goflychat"
}
```
* Install and Configure Golang
  Run the following commands:
```php
wget https://studygolang.com/dl/golang/go1.20.2.linux-amd64.tar.gz
tar -C /usr/local -xvf go1.20.2.linux-amd64.tar.gz
mv go1.20.2.linux-amd64.tar.gz /tmp
echo "PATH=\$PATH:/usr/local/go/bin" >> /etc/profile
echo "PATH=\$PATH:/usr/local/go/bin" >> ~/.bashrc
source /etc/profile
go version
go env -w GO111MODULE=on
go env -w GOPROXY=https://goproxy.cn,direct
```
* Download the Source Code

  Clone the repository in any directory:
```php
git clone https://github.com/taoshihan1991/goflylivechat.git
cd goflylivechat  
 ```  
* Initialize the Database
 ```php
 go run main.go install
 ```  
* Run the Application
```php
 go run main.go server
 ```
* ​​Build executable
```php
 go build -o gochat
```
* ​​Run binary​​:
```php
  Linux: ./gochat server (optional flags: -p 8082 -d)
  
  Windows: gochat.exe server (optional flags: -p 8082 -d)
```  
* Terminate the Process
```php
   killall gochat
``` 

Once running, the service listens on port 8081. Access via http://[your-ip]:8081.

For domain access, configure a reverse proxy to port 8081 to hide the port number.

### Docker deployment

Configure `.env` with real database passwords and long random session/JWT secrets, then run:

```bash
docker compose up -d --build
```

The first startup imports `import.sql` automatically. Open `http://localhost:8081` after the app container is healthy. Set `GOFLY_ALLOWED_ORIGINS` to the exact website origins that embed the chat widget, separated by commas. Set `GOFLY_SESSION_SECRET` and `GOFLY_JWT_SECRET` to long random values in production.

MariaDB is also available on host port `3306` for external database clients. Connect to the Docker host IP with database `goflychat`, user `goflychat`, and the password from `GOFLY_DB_PASSWORD` in `.env`. Public internet access also requires TCP port `3306` to be reachable through the host firewall and any upstream router or cloud security group. Use a strong database password before allowing public access.

The database, installation lock, and uploaded files are stored in named Docker volumes. To reset the demo database and files, run `docker compose down -v`.

The Dockerfile uses DaoCloud's domestic Docker Hub mirror, Aliyun's Alpine mirror, and `goproxy.cn` for Go dependencies. If a mirror is temporarily unavailable, replace the `m.daocloud.io` prefix with another reachable domestic mirror.

### 一键安装到 Linux 服务器

在本机运行，复用当前 Dockerfile 和 Compose。本机需启动 Docker（含 Buildx），服务器需可通过 root SSH 登录；自动安装 Docker 支持 Debian/Ubuntu，已有 Docker 和 Compose >= 2.24.4 的其他 Linux 也可使用。支持 x86_64 和 ARM64。

```bash
bash scripts/deploy-linux.sh
```

首次运行按提示输入服务器地址、SSH 端口（默认 22）、用户（默认 root）及可选私钥路径。SSH 连通后，脚本自动创建本机 `scripts/deploy.env` 并设置权限 600；以后直接运行同一条命令。登录密码由 SSH 提示输入，不保存；使用密钥或 ssh-agent 时可免密登录。配置文件不会进入 Git 或 Docker 构建上下文。

脚本会安装 Docker、上传并校验本机项目根目录的 `.env`、本机构建并上传应用镜像、启动 MariaDB、首次初始化并替换默认客服密码，最后等待后台页面健康检查。本机 `.env` 必须存在，其中数据库密码和会话/JWT 密钥必须是至少 32 字符的非示例值。自动化环境也可通过 `DEPLOY_HOST` 等环境变量配置；`SSH_PASSWORD` 环境变量模式需要本机安装 `sshpass`。高级配置项见 `scripts/deploy.env.example`，无需复制模板。

默认目录 `/opt/goflylivechat`，后台 `http://服务器IP:8081/login`，账号 `agent`，初始随机密码在部署输出以及服务器的 `initial-admin-password.txt` 中。云安全组需放行 TCP 8081（修改端口时相应调整）。数据库发布到宿主机 TCP 3306，外网客户端连接服务器 IP、数据库 `goflychat`、用户名 `goflychat`，密码取服务器 `.env` 的 `GOFLY_DB_PASSWORD`；服务器防火墙及云安全组需放行 3306，建议仅允许你的客户端 IP。远端需能访问 Docker 官方软件源及 Compose 中的 MariaDB 镜像地址。HTTPS 和域名反代需另行配置。

重复运行同一条命令即可更新应用，并用本机 `.env` 更新远端配置。配置先上传为权限 600 的 `.env.upload`，通过密钥和 Compose 校验后，将远端原 `.env` 备份为 `.env.backup` 并替换；校验失败时保留原配置。后续更改端口、允许来源或 App 接入配置，请修改本机 `.env` 后重跑。本机 `.env` 不进入 Git 或 Docker 镜像，`scripts/deploy.env` 仍只在本机读取。已有数据库的密码必须沿用服务器当前值，修改 `.env` 不会更改数据卷中数据库账号的实际密码。数据库、安装锁、附件和头像保留；更新会重建应用容器，已有聊天连接可能短暂中断；更新前请自行备份数据库和数据卷。脚本不执行数据删除或自动数据库回滚。

与 App 后端同机部署时，生产 Compose 使用共享网络 `gofly-app`，部署脚本自动创建或复用。先部署 App 后端的 `myapp`，再运行客服部署脚本；客服 `.env` 设置 `GOFLY_APP_API_BASE_URL=http://myapp:8080`，后端之间通过容器名直接通信。手机访问的客服 URL 和允许来源继续填写公网 HTTPS 域名。

远端排查命令（按实际部署目录调整）：

```bash
cd /opt/goflylivechat
docker compose -p goflylivechat -f docker-compose.yml -f compose.production.yml ps
docker compose -p goflylivechat -f docker-compose.yml -f compose.production.yml logs --tail=100 app db
```

如检测到已有数据却缺少 `.env` 或安装锁，脚本会停止，避免重新生成密码或执行会删除旧表的 `import.sql`。请恢复原配置/安装锁再重跑，不要删除数据卷。当前一台服务器使用固定 Compose 项目名 `goflylivechat`，不支持同机多实例。

离线验证：`python3 -m unittest discover -s tests -p 'deploy_linux_test.py' -v`。

### AI 客服

默认关闭。首次启动自动创建 `ai_setting` 并给 `visitor` 添加接待状态字段和索引。已有数据库无需重导 `import.sql`。生产升级前请备份数据库并确认迁移权限。

1. 配置至少 32 字节的随机 `GOFLY_JWT_SECRET`，保持各次启动一致。API Key 使用从该值派生的密钥加密保存。轮换后需要重新填写 API Key，并重新登录。
2. 管理员打开「设置 → AI 客服」。填写公网 HTTPS 根地址（例如 `https://api.example.com/v1`）、服务商的模型 ID 和密钥。服务端追加 `/chat/completions`，使用 Bearer 认证，要求支持非流式文本和按提示返回 JSON。更换根地址需重填密钥。
3. 上传 UTF-8 Markdown，表单总大小不超过 2 MB。每条以 `#### T01｜问题` 开始，编号唯一，下一行用 `**可以这样回**：答复` 或 `**仅供人工回复**：答复`。只检索前者的标题与单行答复。新版通过校验才替换，留空沿用。配置在当前进程即时生效，其他副本需重启加载。
4. 打开自动接待并保存。图片开关独立，开启前确认服务商支持 `image_url` 的 Base64 数据。生成答复使用最近 50 条消息，文字按规则脱敏。后台增量整理排障摘要，保存脱敏后的设备、现象、已尝试步骤和结果，摘要落后或接口失败时继续使用近期消息。摘要请求会增加 API 调用，模型可能误判或遗漏。文字追问可附带前 3 条内、10 分钟内最近的一张访客截图。仅允许上传时已开启自动接待和识图的访客图片。人工接待、来源状态不明的旧图和最近一次恢复接待之前的图片，不再发给模型。图片内容不会脱敏。若服务密钥变更导致 API Key 无法读取，自动接待暂停，原密文保留，管理员可恢复原服务密钥并重启，或重新输入 API Key 并启用。
5. 自动回复限于隈影业务、相关技术排障和简短寒暄。模型结合最近消息、图片和本地检索结果自行组织答复。业务政策须引用适用条目，缺少依据时提示核实。政治和无关话题引导回产品咨询，混合提问只处理隈影相关部分。上传知识库前请审核所有对客原文。
6. 客服生成的自由回复在发送前使用当前配置的模型另发一次审核请求，提交本会话截至当前消息最近 50 条的脱敏文字、可归属图片和候选回复。优先发送最近的图片，较早图片受识别开关、归属或 20 MiB 限制时标记为未送审；非图片附件标记为未送审。当前图片无法审核时不放行。后台分批扫描更早历史并持续更新风险类别与扫描游标，不保存敏感原文；旧风险类别不会自动阻止无关的正常咨询。扫描未完成或历史附件不可读时告知审核模型，依赖缺失内容或无法判断的回复使用固定话术。人工接待期间暂停新的历史扫描；审核拒绝或不可用时使用固定话术并在后台提示。历史扫描及回复审核会增加模型调用费用，图片不会脱敏，审核仍可能漏判或误判。
7. 客服在会话中打开「人工接待」或直接发言后，暂停该会话的自动回复。所有客服共享此开关。手动关闭后从下一条新消息恢复，不补发旧回复。客户要求人工、业务需核实或接口重试失败时，仅提醒客服，不自动切换接待模式。

历史分类请求连续失败时依次等待 1、2、4、8 分钟再试。连续失败 5 次后，至少等待 16 分钟且有新的访客消息才会再次尝试。无法读取的内容会保留缺失标记，即使扫描进度已追上。普通消息按访客单独限频，另设共享 IP 总量上限。

独立网页访客在 AI 开启时需随发消息和上传图片请求在 `token` 头携带访客登录返回的凭证，内置页面已处理。App 仍使用原会话鉴权。

### 客服登录有效期

客服登录和每次成功续期后有效 30 天。打开可见的后台页面或在其中点击、输入、滚动会触发续期，连续操作时每分钟最多成功续期一次。后台轮询、WebSocket 心跳和收到访客消息不会续期。连续 30 天没有成功续期需重新登录。旧版凭证仍按原 24 小时期限校验，在过期前刷新新版后台即可续期。App 访客会话不受影响。

### 共享会话

所有有效客服账号共享在线和最近访客、历史消息、会话附件及未读状态。客服各自登录后可同时回复同一访客，消息记录实际回复人。访客的原始接入账号仍用于路由和自动回复配置。访客只能查看自己的会话。

升级前请核对已有客服账号，尤其是过去允许自行注册时创建的账号。升级后登录页不再提供注册，管理员（用户 ID 为 1）可在“设置 → 添加客服”创建账号。请勿多人共用同一账号，新聊天连接会替换旧连接。

### Unread messages

The online and recent visitor lists show unread incoming message counts; the Chat menu shows their total, including offline visitors. Counts are stored in the database and restored after refreshing or signing in again. Opening a conversation marks incoming messages through its newest displayed message ID as read. Messages received while the chat is hidden stay unread. Existing messages whose database status is still `unread` are included in the initial counts.

访客列表上方的“一键已读”会将团队未读汇总中的访客来信批量设为已读，包括离线访客，并刷新访客角标和聊天入口总数；其他客服同步更新未读数，客服发出的消息及汇总之后新到的消息保持原状态。操作失败时保留未读提示，可重试。

所有客服离线时，同一访客在任一客服人工回复前仅收到一次离线提醒；刷新、重连、服务重启及继续留言不会重复提醒。人工回复后，下一轮离线留言可以再次提醒；关键词自动回复不会重置这一轮咨询，自动回复也不会清除用户来信的未读状态。仍使用后台配置的离线文案，客服在线状态仍以 WebSocket 连接为准。

With a customer service token, `GET /message_unread` returns `result.counts` keyed by visitor ID and `result.total`. `GET /message_status?visitor_id=...` returns the authenticated recipient's incoming unread count. `POST /message_status` requires `visitor_id` and a positive `last_message_id`; it marks only incoming messages through that ID as read. Both message-status endpoints also accept the visitor's own token, with the direction reversed, and restrict visitors to their own conversation.

### Customer Service Integration
Chat Link

http://127.0.0.1:8081/livechat?user_id=agent

Popup Integration

```
<script>
    (function(global, document, scriptUrl, callback) {
        const head = document.getElementsByTagName('head')[0];
        const script = document.createElement('script');
        script.type = 'text/javascript';
        script.src = scriptUrl + "/static/js/chat-widget.js";
        script.onload = script.onreadystatechange = function () {
            if (!this.readyState || this.readyState === "loaded" || this.readyState === "complete") {
                callback(scriptUrl);
            }
        };
        head.appendChild(script);
    })(window, document, "http://127.0.0.1:8081", function(baseUrl) {
        CHAT_WIDGET.initialize({
            API_URL: baseUrl,
            AGENT_ID: "agent",
        });
    });
</script>
```
### Important Notice  
The use of this project for illegal or non-compliant purposes, including but not limited to viruses, trojans, pornography, gambling, fraud, prohibited items, counterfeit products, false information, cryptocurrencies, and financial violations, is strictly prohibited.  

This project is intended solely for personal learning and testing purposes. Any commercial use or illegal activities are explicitly forbidden!!!  



### Copyright Notice
This project provides full-featured code but is intended ​​only for personal demonstration and testing​​. Commercial use is strictly prohibited.

By using this software, you agree to comply with all applicable local laws and regulations. ​​You are solely responsible for any legal consequences arising from misuse.​
