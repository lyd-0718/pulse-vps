# 按成员自建流量统计与配额管理

本文档说明 Prism（`pulse-vps`）按成员统计自建 AnyTLS 流量、月配额管控、员工自助查询、客户端用量下发、新节点 `sing-box` 一键安装/升级 SOP，以及相关 API、数据表与上线变更记录。

---

## 1. 功能定位与统计口径

| 维度 | 规则与口径 |
| --- | --- |
| **默认月配额** | `500 GB / 月`（按二进制 GiB 换算，`1 GB = 1024³ Bytes`）；支持全局修改为 `0`（不限）或 `1 ~ 100000 GB`（最多两位小数），成员可单独覆盖为「继承默认 / 自定义 GB / 不限流量」。 |
| **计费周期与重置** | 按北京时间（`UTC+8`）自然月计费，**每月 1 日 `00:00` 自动切换新周期**。控制面每分钟检测跨月，跨月后自动恢复因硬断网暂停的成员并触发订阅 Worker 同步。 |
| **历史数据留存** | 月汇总表保留最近 **18 个月**，日明细表保留最近 **180 天**，批次去重表保留 **24 小时**；由控制面每小时执行的清理任务自动回收。 |
| **超额处理策略** | 默认**「仅标红不断网」**（软提醒：管理后台与员工 `/me` 标红提示，不中断连接）；后台支持一键开启**「超额自动断自建节点」**（硬断网：超额成员数秒内从各节点 AnyTLS 用户列表剔除）。下月 1 日 `00:00` 自动重置、管理员提额或一键清零本月流量后，自建节点自动恢复。 |
| **账号统计范围** | **仅统计 Prism 托管的个人 AnyTLS 账号**：`u_<8hex>`（常规自建节点）与 `u_<8hex>_res`（家宽/受限出口节点），二者合并计入个人月配额并分别记录上下行与日明细；**自动排除**静态共享/专线账号（如静态出站或内网专用账号）以及未在成员表中的旧共享账号。 |
| **客户端用量展示** | 订阅响应中的 `Subscription-Userinfo` 头**仅展示成员个人自建配额与本月自建用量**，**绝不回落或混入第三方机场流量**；若成员为不限流量（`total <= 0`），则省略该响应头。 |

---

## 2. 系统架构与数据流

```text
┌─────────────────────────────────────────────────────────────────────────┐
│                             VPS 边缘代理节点                             │
│                                                                         │
│  sing-box (with_v2ray_api)                                              │
│    └─ experimental.v2ray_api (127.0.0.1:10085, 仅回环监听)               │
│          │  每 15s h2c gRPC QueryStats(reset=true)                      │
│          │  重启前 BeforeRestart 末次采集                                │
│          ▼                                                              │
│  pulse-vps-agent (v1.3.2+)                                              │
│    ├─ 仅匹配 u_<8hex> / u_<8hex>_res 增量（排除静态/共享账号）           │
│    ├─ SIGTERM 3s 有界冲刷 + 0600 原子状态文件断点续传                    │
│    └─ 缺 with_v2ray_api 时自动剥离统计降级，保障账号同步与吊销不中断      │
└──────────────────────────┬──────────────────────────────────────────────┘
                           │ POST /api/agent/report (附带 userTrafficBatch)
                           │ 响应返回 ackTrafficBatchId + proxySyncHash
                           ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                       pulse-vps-server (控制面)                         │
│                                                                         │
│  SQLite (WAL)                                                           │
│    ├─ member_traffic_batches  (node_id, batch_id) 24h 幂等去重          │
│    ├─ member_traffic_monthly  18 个月月度分类型上下行（饱和加法 + 100GiB限幅）│
│    └─ member_traffic_daily    180 天每日常规/家宽明细                    │
│                                                                         │
│  UsageSyncThrottler（保护 Cloudflare Free KV 1,000 次/天写入预算）       │
│    ├─ 常规增量：≥ 30 分钟 且 至少一名限额成员变化 ≥ 1 GiB（跳过不限额成员）│
│    └─ 快速通道：跨月 / 新超额（1 分钟最小冷却 + pendingExceededAt 滞留补推）│
└──────────┬───────────────────────┬───────────────────────┬──────────────┘
           │                       │                       │
           ▼                       ▼                       ▼
   管理后台「团队与订阅」      员工自助页 /me        cf-sub-worker (KV)
   配额/开关/清零/排行/明细   实时进度条（秒级可见）  Subscription-Userinfo
                                                    （仅个人自建配额，零机场回落）
```

### 各环节关键保护机制

1. **采集端（`pulse-vps-agent`）**
   - **轻量纯 Go h2c gRPC**：直接通过 HTTP/2 cleartext 调用本机 `StatsService/QueryStats`，校验 `HTTP 200`、`Content-Type: application/grpc*` 与 `4 MiB` 响应上限，避免截断吞掉 HTTP/2 Trailer 中的 `Grpc-Status`。
   - **无丢数重启与地址切换**：ProxySync 修改配置重启 `sing-box` 前，先向**运行中的旧监听地址**执行 `BeforeRestart` 采集；仅在重载成功后才切换 `TrafficCollector` 监听地址，避免改端口或失败回滚造成丢数或污染地址。
   - **优雅退出与断点续传**：收到 `SIGTERM` 时执行最多 3 秒的有界冲刷（1 秒末次采样 + 最多两次上报）；若控制面暂不可达，将未获 ACK 的 `inFlight` 与 `accum` 原子写入 `0600` 权限的状态文件（默认 `/var/lib/pulse-vps-agent/traffic-state.json`，不可写时回落系统临时目录，可用 `--traffic-state` 指定），重启后沿用原 `BatchID` 幂等补传。
   - **统计降级保底**：当节点运行未编译 `with_v2ray_api` 的默认 `sing-box` 时，Agent 在 `sing-box check` 识别失败后自动剥离 `experimental.v2ray_api` 完成 AnyTLS 账号同步，并通过 `statsDegraded` / `statsWarning` 汇报给管理后台，确保流量统计故障绝不阻塞密码吊销或安全踢线。
   - **全员超额/停用哨兵保底**：在关闭旧密码兼容（`KeepLegacy=false`）且不含静态账号的节点上，若全部成员超额或停用导致可用用户列表为空，Agent 自动注入 `__prism_nobody__` 哨兵账号（配 32 字节 CSPRNG 随机密码并幂等复用），满足 `sing-box` 对 `anytls.users` 非空的要求并立即踢掉最后一名超额用户。

2. **控制面（`pulse-vps-server`）**
   - **幂等与账期归属**：基于 `(node_id, batch_id)` 事务级去重，重复重传自动作为幂等空操作忽略；在 `-5 分钟 ~ +24 小时` 合理偏差内尊重批次 `capturedAt`，确保跨月初午夜的重传记入正确月份。
   - **溢出与异常放大防护**：Go 内存聚合与 SQLite `ON CONFLICT DO UPDATE` 全链路使用饱和加法（`satAddInt64` + `MAX(0, col)` 封顶 `MaxInt64`），杜绝有符号 `int64` 溢出翻转为负数；单节点单批次单用户施加 **100 GiB** 物理限幅并输出截断日志，防止单个泄露的节点 Token 瞬间打爆全员配额。
   - **内存预判降低 SQLite 压力**：`ReadyForCheck` 在 30 分钟冷却期内直接拦截 >99% 的常规心跳，避免每次上报都扫描 `member_traffic_monthly`。
   - **删除成员与孤儿清理**：删除成员同事务清理月/日流量表，查询通过 `INNER JOIN members` 过滤孤儿行。

---

## 3. 后台管理与员工使用说明

### 管理员操作（后台「团队与订阅」）

1. **调整全局默认月配额**
   - 在「团队与订阅」顶部卡片修改「默认月配额」并保存（默认 `500 GB`）。
   - 支持填写 `0`（不限流量）或 `1 ~ 100000` 之间的数值（最多两位小数）；输入框清空后会被拦截，防止误将全局配额静默设为不限。
   - 修改后对所有设为「继承默认」的成员立即生效，并同步推送至 `cf-sub-worker`。

2. **调整单人月配额**
   - 在新建或编辑成员弹窗的「月流量配额（自建 + 家宽）」中三选一：
     - **继承默认**：跟随顶部全局默认月配额（数据库存储为 `-1`）。
     - **自定义 GB**：为该成员设置独立上限（`1 ~ 100000`，支持小数）。
     - **不限流量**：不受月配额限制（数据库存储为 `0`），客户端不展示 `Subscription-Userinfo`。

3. **切换超额断网开关**
   - 顶部「超额自动断自建节点」开关默认关闭（**仅标红不断网**）。
   - 开启后，当前及后续超额成员会在数秒内通过 ProxySync 从各节点 AnyTLS 列表剔除；若关闭开关、提高成员配额、清零本月流量或到达下月 1 日 `00:00`，自建节点自动恢复。

4. **一键清零本月流量**
   - 在成员列表行或成员详情弹窗中点击「清零本月」并二次确认。
   - 后端在同一事务内清零该成员当月 `member_traffic_monthly` 记录并删除当月 `member_traffic_daily` 明细，同时记录 `quota_reset_usage` 审计日志；若成员此前因超额断线，会立即触发恢复与 Worker 同步。

5. **按流量排行与明细查看**
   - 点击列表工具栏「按流量排行」可切换按本月自建已用流量降序排列。
   - 点击成员打开详情弹窗，可查看近 12 个月月度汇总及近 31 天日明细（常规与家宽分列）。

6. **识别统计降级节点**
   - 在 ProxySync 节点状态区域，若节点带有 `sing-box 未编译 with_v2ray_api` 告警，表示该节点账号同步正常但流量统计已降级，按第 4 节 SOP 升级该节点的 `sing-box` 二进制即可恢复采集。

### 员工使用说明（自助页 `/me` 与客户端）

- **员工自助页 `/me`**：登录后直接查看「本月自建流量」实时进度条、已用/配额、剩余流量、上/下行细分及家宽流量占比。数据直连控制面，秒级更新；用量达到 `80%` 显示琥珀色提醒，达到 `100%` 显示红色「已超额」（开启硬断网时显示「已超额暂停」与恢复说明）。
- **代理客户端（Clash / Shadowrocket / Surge / sing-box 等）**：刷新订阅后客户端会从 `Subscription-Userinfo` 读取个人自建配额与本月已用量。受 Worker KV 同步节流策略（间隔 ≥ 30 分钟且单人增量 ≥ 1 GiB，超额/清零/调额立即触发）影响，客户端展示会有少量延迟，实时精确数据以 `/me` 为准。

---

## 4. 新节点接入 SOP（带 `v2ray_api` 的 `sing-box` 安装与升级）

上游 `SagerNet/sing-box` 官方默认预编译包（`release/DEFAULT_BUILD_TAGS`）不包含 `with_v2ray_api`。需要按成员统计流量的 AnyTLS 节点，请安装 Prism 提供的静态编译版本。

### 一行命令安装 / 升级

在目标 Linux 节点（支持 `amd64` / `arm64`，需 `root` 权限）执行：

```bash
curl -fsSL https://<your-prism-domain>/install-singbox.sh | sudo bash
```

若节点使用了自定义服务名、二进制路径或配置路径，可通过 CLI 参数或环境变量显式覆盖：

```bash
# CLI 参数方式
curl -fsSL https://<your-prism-domain>/install-singbox.sh | sudo bash -s -- \
  --bin /usr/local/bin/sing-box \
  --service sing-box@anytls \
  --config /etc/sing-box/anytls.json

# 环境变量方式
curl -fsSL https://<your-prism-domain>/install-singbox.sh | \
  sudo SINGBOX_BIN=/usr/local/bin/sing-box SINGBOX_SERVICE=sing-box bash
```

> 自动探测顺序：脚本优先识别 systemd 单元（`sing-box@anytls`、`sing-box`、`hk-anytls`）并从 `ExecStart` 提取二进制路径与 `-c` / `-C` 配置路径；未检测到时按 `/usr/bin/sing-box` → `/usr/local/bin/sing-box` 等常见路径回退。

### 支持的环境变量与 CLI 参数

| 环境变量 | CLI 参数 | 说明 |
| --- | --- | --- |
| `SINGBOX_BIN` | `--bin <path>` | 目标 `sing-box` 二进制绝对路径（留空自动探测，兜底 `/usr/local/bin/sing-box`） |
| `SINGBOX_SERVICE` | `--service <name>` | 升级后需要重启并验收的 systemd 服务名（留空自动探测） |
| `SINGBOX_CONFIG` | `--config <path>` | 预检用的配置文件或配置目录（文件走 `-c`，目录走 `-C`） |
| `DOWNLOAD_BASE` | `--download-base <url>` | 发布目录前缀（包含 `sing-box-linux-<arch>` 与 `SHA256SUMS`）；默认由控制面 `SINGBOX_STATS_DOWNLOAD_BASE` 注入，兜底为本仓库 `releases/download/singbox-stats` |
| `DOWNLOAD_URL` | `--download-url <url>` | 直接指定二进制下载地址（会按同目录推算 `SHA256SUMS`，或配合下两项使用） |
| `CHECKSUMS_URL` | `--checksums-url <url>` | 显式覆盖 `SHA256SUMS` 下载地址 |
| `EXPECTED_SHA256` | `--expected-sha256 <hex>` | 显式指定期望的 64 位 SHA256 十六进制摘要（设置后跳过下载 `SHA256SUMS`） |

### 内置安全与可靠性机制

- **SHA256SUMS 强制校验**：校验目标二进制 64 位 SHA256 摘要，不匹配或校验文件缺失立即中止，绝不触碰现网二进制。
- **`with_v2ray_api` 能力校验**：执行下载后的二进制 `version` 命令，强制断言输出包含 `with_v2ray_api`。
- **`sing-box check` 预检**：在替换现网二进制前，用新二进制对目标配置（`-c` 或 `-C`）执行配置语法检查。
- **幂等免重启**：若现网二进制 SHA256 与待安装版本完全一致且 systemd 服务处于 `active`，直接退出不重启服务。
- **原子替换防 `ETXTBSY`**：首次升级保留永久备份 `<bin>.pre-stats.bak`；替换时在目标同目录写入 staging 文件并保留原权限/属主，再 `mv -f` 原子覆盖，避免 Linux 运行中替换触发 `Text file busy`。
- **失败自动回滚**：若 `systemctl restart` 失败或等待 2 秒后 `systemctl is-active` 未处于运行态，脚本自动打印最近日志、原子恢复替换前的精确二进制副本并重启恢复服务。

### 新节点接入标准步骤

1. 在新 VPS 上部署基础 `sing-box` 配置与 systemd 服务（含 AnyTLS 入站）。
2. 执行 `curl -fsSL https://<your-prism-domain>/install-singbox.sh | sudo bash` 升级为带 `with_v2ray_api` 的版本。
3. 在 Prism 面板创建节点并执行采集端一键脚本（`GET /install.sh`）安装 `pulse-vps-agent`（`v1.3.2+`）。
4. 在节点的 ProxySync 设置中填写服务名、二进制路径、配置路径与 AnyTLS `inboundTag` 并启用同步，确认后台节点状态正常且无 `statsDegraded` 提示。

### 通过 GitHub Actions 编译发布新版 `sing-box`

仓库内置了手动触发工作流 [`.github/workflows/build-singbox-stats.yml`](../.github/workflows/build-singbox-stats.yml)：

1. 打开 GitHub 仓库 → **Actions** → **Build sing-box with v2ray_api** → **Run workflow**。
2. 输入上游 `SagerNet/sing-box` 版本号（如 `1.14.6`，工作流内置语义化版本正则校验以防脚本注入）。
3. 工作流会自动拉取对应 Tag、按上游 `go.mod` 对齐 Go 版本，静态交叉编译 `linux/amd64` 与 `linux/arm64`（编译标签：`with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_acme,with_clash_api,with_v2ray_api`），现场校验 `with_v2ray_api` 并产出 `SHA256SUMS`。
4. 自动同步发布两个 Release：
   - 归档标签 `singbox-stats-v<version>`（固定版本留档）
   - 滚动标签 `singbox-stats`（供 `/install-singbox.sh` 默认拉取）
   - 两处发布均显式传入 **`--latest=false`**，**绝不劫持** `pulse-vps-agent` 依赖的 `releases/latest`。

### 单节点显式关闭统计与降级行为

- **显式关闭**：在节点 ProxySync 配置中将 `statsListen` 设为 `"off"`（不区分大小写）。服务端会下发空 `StatsListen`，Agent 自动从 `sing-box` 配置中移除 `experimental.v2ray_api`（若 `experimental` 变空则一并清理）并停止轮询。
- **自定义监听端口**：若本机 `127.0.0.1:10085` 已被其他进程占用，可将 `statsListen` 改为其他回环地址（如 `127.0.0.1:10086`）；后端校验仅允许 `127.0.0.1` / `::1` / `localhost`。
- **自动降级**：节点未设 `"off"` 但仍运行未编译 `with_v2ray_api` 的二进制时，Agent 自动剥离统计段完成 AnyTLS 账号同步，后台显示降级警告提示管理员升级。

---

## 5. 关键 API 与数据库表速查

### HTTP API

| 方法与路径 | 鉴权 | 说明 |
| --- | --- | --- |
| `PUT /api/members/settings` | 管理员 | 更新全局成员设置，支持 `defaultQuotaGb`（`0` 不限或 `1~100000`）与 `quotaEnforce`（`bool`），写审计并触发 ProxySync / Worker 同步。 |
| `GET /api/members/{id}/traffic` | 管理员 | 查询成员当月实时用量 `current`、近 12 个月 `monthly` 汇总与近 `days`（Query 参数，默认 `31`，上限 `90`）天 `daily` 明细。 |
| `POST /api/members/{id}/reset-traffic` | 管理员 | 同事务清零当月月汇总与当月日明细，记录 `quota_reset_usage` 审计，触发 ProxySync 恢复与 Worker 同步。 |
| `GET /api/members` / `POST /api/members` / `PUT /api/members/{id}` | 管理员 | 成员列表附带实时 `traffic` 对象；新建/编辑支持 `quotaGb`（`-1` 继承默认、`0` 不限、`1~100000` 自定义）。 |
| `GET /api/me` | 成员会话 | 返回员工自助页所需的实时自建流量状态（含 `cycleKey`、`resetAt`、`effectiveQuotaGb`、`usedBytes`、`remainingBytes`、`usagePct`、`exceeded`、`enforced`）。 |
| `POST /api/agent/report` | 节点 Token | 采集端心跳接口；附带 `userTrafficBatch` 时幂等入库并在响应返回 `ackTrafficBatchId` 与 `proxySyncHash`。 |
| `GET /install-singbox.sh` | 公开只读 | 返回与 `scripts/install-singbox-stats.sh` 一致的安装脚本（`Content-Type: text/x-shellscript`，`Cache-Control: no-store`），默认下载地址取自控制面 `SINGBOX_STATS_DOWNLOAD_BASE`。 |

### SQLite 表与关键配置项

| 对象 | 结构 / 说明 |
| --- | --- |
| `member_traffic_monthly` | 主键 `(member_id, cycle_key)`，字段 `std_up` / `std_down` / `res_up` / `res_down` / `updated_at`（保留 18 个月，`cycle_key` 为北京时间 `YYYY-MM`）。 |
| `member_traffic_daily` | 主键 `(member_id, day_key)`，字段 `std_bytes` / `res_bytes`（保留 180 天，`day_key` 为北京时间 `YYYY-MM-DD`）。 |
| `member_traffic_batches` | 主键 `(node_id, batch_id)`，字段 `created_at`（保留 24 小时，用于批次幂等去重）。 |
| `members.quota_gb` | `REAL NOT NULL DEFAULT -1`：`-1` 继承全局默认、`0` 不限、`>0` 自定义月配额（GB）。 |
| `settings` 键 | `default_member_quota_gb`（默认 `500`）、`quota_enforce_enabled`（`0` 仅标红 / `1` 超额断自建节点）、`sub_sync_dirty`。 |
| 控制面启动参数 / 环境变量 | `--singbox-download-base` / `SINGBOX_STATS_DOWNLOAD_BASE`：覆盖 `/install-singbox.sh` 内置的默认 `DOWNLOAD_BASE`。 |
| Agent 启动参数 | `--traffic-state`：自定义未 ACK 流量持久化文件路径（默认 `/var/lib/pulse-vps-agent/traffic-state.json`，文件权限 `0600`）。 |

---

## 6. 上线与评审变更记录（2026-12-09）

### 核心提交与发布里程碑

| 仓库 / 产物 | 版本 / Commit | 变更摘要 |
| --- | --- | --- |
| `lyd-0718/pulse-vps` | `ec7950c` | 首次上线按成员 AnyTLS 流量统计（`v2ray_api` 采集、SQLite 月/日/批次表）、管理后台配额/开关/清零/排行/明细、员工 `/me` 流量进度条与 Worker 节流同步。 |
| `lyd-0718/pulse-vps` | `1a49084` | 落实全量审查加固（9 项）、升级 `pulse-vps-agent` 至 `v1.3.2`、新增 `.github/workflows/build-singbox-stats.yml`、一键安装脚本 `scripts/install-singbox-stats.sh` 与 `GET /install-singbox.sh` 路由。 |
| `lyd-0718/cf-sub-worker` | `5f19952` | 订阅响应 `Subscription-Userinfo` 改为仅展示成员个人自建配额与用量，绝不回落或泄露第三方机场流量。 |
| `lyd-0718/cf-sub-worker` | `05958a8` | 落实 Worker 审查加固（5 项）：严格安全整数校验、KV 幂等免写、移除 `renderSub` 中未使用的 `upstreams` 死读取、修复预览超额负数显示与补齐单测（1,344 项全通过）。 |
| GitHub Release | `singbox-stats-v1.14.6` / `singbox-stats` | 通过 GitHub Actions 编译发布含 `with_v2ray_api` 的静态二进制（`linux/amd64`、`linux/arm64`）与 `SHA256SUMS`，并核验 `releases/latest` 未被劫持。 |
| 线上灰度与全量升级 | `pulse-vps-agent v1.3.2` | 控制面与全量被监控节点完成备份升级并验收 `active`；全网 AnyTLS 节点持续稳定上报实时流量批次，ProxySync 状态正常、零 `v2ray_api` 报错。 |

### Gemini 4 Carbon (High) 14 项安全与稳定性审查修复清单

#### `pulse-vps`（9 项，提交 `1a49084`）

1. **[Critical] 缺 `with_v2ray_api` 阻塞安全吊销**：新增 `statsListen: "off"` 显式关闭与残留配置清理；当 `sing-box check` 报缺少 `with_v2ray_api` 时自动剥离统计降级完成 AnyTLS 账号同步并上报 `statsDegraded` / `statsWarning`。
2. **[High] 硬断网全员超额时拒写空用户列表**：在 `KeepLegacy=false` 且无静态账号节点上，可用用户数为 `0` 时注入 `__prism_nobody__` + 32 字节 CSPRNG 随机密码（优先幂等复用），确保最后一名超额/停用成员可立即断线。
3. **[High] `IngestUserTrafficBatch` 有符号 `int64` 溢出与单批次无上限**：全链路改用 `satAddInt64` 饱和加法及 SQLite `MAX(0, col)` 封顶保护，并施加单节点单批次单用户 `100 GiB` 物理限幅与截断告警日志。
4. **[High] 重启前提前覆盖 `TrafficCollector.addr`**：将监听地址更新延后至 `ApplyAndReload` 成功返回后，确保 `BeforeRestart` 始终向运行中的旧端口采集末次流量，失败回滚不污染地址。
5. **[Medium] Agent `SIGTERM` 退出不冲刷丢流量**：退出前执行 3 秒有界冲刷，未获 ACK 自动原子落盘 `0600` 状态文件，重启后沿用原 `BatchID` 幂等续传。
6. **[Medium] 删成员残留孤儿行、1 分钟冷却丢超额边沿与历史表缺清理**：删成员同事务清理流量表并 `INNER JOIN members`；`ShouldSync` 跳过不限额成员并引入 `pendingExceededAt` 滞留补推；`PruneOldHistory` 补充 180 天日表 / 18 个月月表 / 24 小时批次表清理。
7. **[Medium] 后台空配额静默置 `0`、小数拦截、详情弹窗竞态与清零不一致**：空输入显式拦截、配额输入改 `step="any"`、详情加载加请求序号防串数据；清零事务同步删除当月日明细并自动刷新详情弹窗。
8. **[Low] 冷却期内高频心跳反复查库**：接入 `ReadyForCheck` 内存预判，30 分钟冷却期内直接跳过 >99% 的 `LoadCycleTrafficMap` 查询。
9. **[Low] `QueryV2RayStats` 缺少 gRPC 响应头校验与截断吞 Trailer**：校验 `HTTP 200` 与 `Content-Type: application/grpc*`，读取 `4 MiB + 1` 超限显式报错，保证非零 `Grpc-Status` 不被静默丢弃。

#### `cf-sub-worker`（5 项，提交 `05958a8`）

10. **[Medium] `PUT /api/internal/profiles` 无条件写 KV 与不限流成员波动用量**：`total <= 0` 时省略 `rec.usage`，单次序列化并与 KV 现值比对实现幂等免写。
11. **[Medium] `usage` 数值清洗边界缺陷**：新增 `sanitizeUsageInt` / `sanitizeUsage`，严格仅接受有限数字或纯十进制数字字符串，钳制至 `[0, Number.MAX_SAFE_INTEGER]` 杜绝科学计数法，非法 `usage` 返回 HTTP `400`。
12. **[Low] `renderSub` 遗留未使用的 `upstreams` KV 读取**：移除死读取，每次 `/sub`、`/api/preview`、`/api/match` 节省 1 次 KV 读操作。
13. **[Low] 管理端预览弹窗在软超额时显示负数 MB**：对剩余流量增加 `Math.max(0, ...)` 钳制。
14. **[Low] 单测 Mock 字段失真与多格式覆盖不足**：对齐真实缓存节点结构，补齐 5 种客户端格式、`/sr`、预览、非托管零回落、KV 幂等免写与异常 `usage` 400 断言。
