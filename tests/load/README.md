# 聊天并发压测

在项目根目录执行，需要 Node.js 22+（包含原生 `WebSocket`）及正在运行的 Docker：

```sh
node tests/load/run.mjs
```

默认先进行 10、50 访客的两段预热（各 10 秒），再让 **100 个访客 + 5 个不同客服保持 WebSocket 连接，持续 600 秒**。每轮同时发送 100 条访客消息、5 条客服回复，完成本轮请求后等待 5 秒再发送下一轮，并交错执行消息历史查询、未读汇总查询和已读确认。每个虚拟客户端使用不同的模拟来源 IP；仅独立压测网络的网关被配置为可信代理。普通访客发言按来源 IP 限流，客服按账号限流。脚本另行验证同一访客连续发送会被拒绝。

脚本在当前工作区构建独立镜像，创建临时数据库、应用容器及网络。应用与数据库分别限制为 2 CPU / 512 MiB，应用仅映射至随机本机端口。脚本先断言临时库为空，再用 `import.sql` 初始化。所有测试用户和消息都写入该临时库。结束时移除本轮容器、匿名卷、网络和镜像标签，不连接现有应用或数据库。

测试覆盖：

- HTTP 状态与业务返回码、数据库保存的消息 ID。
- 所有客服都应收到访客发言和团队回复，目标访客只接收本会话的回复。逐条核对接收人、方向、消息 ID 和投递次数，只有实际发送回复的客服能收到自己的 `client_message_id`。
- 每个客服都按团队范围核对未读数。汇总请求进行期间到达的新消息合并到下一次刷新，已读确认只覆盖已经展示的消息 ID。
- 客服和访客重连、客服重新登录、应用重启后的未读恢复及继续收发。
- 最终逐条核对 SQL 消息内容、客服、访客、方向、已读状态。
- 请求及实时消息延迟分位数、容器 CPU/内存、数据库连接情况。

结果写入 `reports/loadtest-<时间与随机标识>/result.json`；同目录保存构建与脱敏后的应用日志，以及最终核对前的 SQL 消息行快照。单次请求或消息校验失败会计入错误并继续运行至阶段截止时间；初始化失败仍立即停止。`phaseFailures` 和每个检查点的 `status` 记录失败阶段。`steadyOutcome` 单独记录持续负载结果，`status` 包含恢复检查，因此持续负载通过、连接关闭失败时整体仍以非零状态退出。`closeCompletionTimeouts` 记录连接关闭超过 5 秒的客户端；检查点分别记录 OPEN 和 CLOSING 连接，不将它们混算为活跃连接。

短程预检及指定输出位置：

```sh
LOADTEST_SECONDS=5 node tests/load/run.mjs
LOADTEST_OUTPUT=reports/my-loadtest node tests/load/run.mjs
LOADTEST_VISITORS=500 LOADTEST_AGENTS=5 LOADTEST_CONNECT_BATCH=25 LOADTEST_CONNECT_DELAY_MS=100 LOADTEST_SECONDS=5 node tests/load/run.mjs
```

`LOADTEST_SECONDS` 支持 5–3600 秒；`LOADTEST_MEMORY_MIB` 调整临时应用/数据库容器内存上限，默认 512 MiB；`LOADTEST_VISITORS` 支持 10–2000 个访客；`LOADTEST_AGENTS` 调整客服数量；`LOADTEST_CONNECT_BATCH` 和 `LOADTEST_CONNECT_DELAY_MS` 用于把连接建立分批，区分连接洪峰和稳定并发；只改变 100 访客阶段，预热和恢复检查仍执行。`Ctrl-C` 请求停止，当前操作结束后清理本轮资源。若进程被强制杀死，需按本轮唯一的 `gofly-load-<runId>` 名称清理残留资源。

运行超过一分钟时，可在 `app.log` 中筛选 `chat_perf` 查看堆内存、协程数、在线连接数、数据库在用连接和等待次数、发送队列溢出及写入错误计数。等待和错误计数为进程启动以来的累计值，应用重启后重新计数。

这是协议级负载，不包含 100 个浏览器的 DOM 渲染。此固定负载用于验证稳定性和消息正确性，不能作为生产服务器最大容量结论。构建使用当前工作区（包括未提交改动），JSON 记录提交号、Go 工作区差异哈希及镜像 ID。

早期脚本使用固定目标时刻并追赶积压，可能触发原有单 IP 限流；现已改为每轮结束后等待 5 秒，跨阶段也共用同一等待时刻，不再追赶，因此实际每秒发送数以 `phases` 中的消息数和时长计算，不能固定写成 21 条/秒。`messageAudit.savedWithoutAcknowledgement` 表示已经入库但发送未得到成功响应的行数；此时整库核对失败，不能仅用投递 `lost=0` 判断发送成功。

诊断数据：`requestErrors` 保留每次请求失败的 HTTP/业务返回码、客户端异常及底层原因；`waves` 保留每轮实际发送时刻与耗时；`clockGaps` 记录事件循环或时钟异常。`message-ledger.json` 保存每条消息的确认和投递记录，`access.log` 保存脱敏的服务端访问日志，便于将落库但响应失败的消息与对应请求关联。原始 `issues` 仍为前 30 条摘要，不能用它替代完整的 `requestErrors`。

专项模式：`LOADTEST_FAULT_TEST=1` 会通过临时本地代理丢弃一次成功响应，验证已落库但客户端未收到响应时的重试风险；`LOADTEST_LIMIT_BOUNDARY=1` 会验证 500ms 拒绝、约 4 秒成功的限流边界。

消息发送会携带 `client_message_id`，故障注入复测使用同一键重试，验证数据库不会重复保存同一消息。
