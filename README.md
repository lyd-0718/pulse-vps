# Prism — 自托管单二进制 VPS 监控面板

给个人的 3～10 台 VPS 做的轻量实时监控台：一台独立小机器跑控制面（Go 单文件，内嵌前端 + SQLite + WebSocket 推送 + 告警），每台被监控的 VPS 跑一个纯 Go 采集端。监控面与被监控机完全隔离，任何一台机器挂掉都能在面板上第一时间看到。

线上实例：`https://vps.ydiws.xyz/`

## 功能

- 主机总览：在线状态、CPU / 内存 / 硬盘、实时上下行、本月流量配额与重置日、到期倒计时、厂商续费直达链接
- 主机详情：两栏布局，左侧每项实时读数与自己的历史曲线并排（CPU / 内存 / 带宽 / 三网延迟，共用时间轴）、全国七大区 × 三网拨测矩阵、Docker 容器；右侧是可用状态、流量配额与预测、硬盘、账单与规格
- 网络拨测：Agent 侧 TCPing（电信 / 联通 / 移动 + 海外基准），主控端每 2 分钟对外部站点做 HTTP 可用性探测
- 可用状态：按天记录每台主机和每个外部站点的可用率，在主页卡片、主机详情和站点列表里以一小条状态条展示，可回看每次中断的起止时间；控制面自身停机或所有主机同时失联的时段记为无数据，不算作主机中断
- 流量预测：按最近几天的日均用量估算周期末会用到多少，配额会提前用完时给出预计日期
- 证书到期：探测 HTTPS 外部站点时顺带读取证书到期时间，临期、过期或域名不匹配时标出
- 资产账单：价格、周期、货币换算、自动续费标记、月度与年度成本汇总
- 成员自建流量与配额：基于 `sing-box` `v2ray_api` 按托管个人 AnyTLS 账号统计月/日流量（默认 500 GB/月、每月 1 日重置、支持软提醒与超额自动断自建节点），含员工 `/me` 进度条与客户端用量同步；详见 [docs/TRAFFIC_QUOTA.md](docs/TRAFFIC_QUOTA.md)
- 全站私密，管理员密码以 PBKDF2-SHA256 加盐存库，可在网页端直接修改

## 目录结构

| 目录 | 内容 |
| --- | --- |
| `src/` | React 19 + Tailwind CSS v4 + Recharts 前端 |
| `shared/` | 前后端共用的 API 类型定义 |
| `server/` | Go 控制面：HTTP API、WebSocket、SQLite (WAL)、告警引擎、外部拨测、一键安装脚本；构建时把 `dist/client` 内嵌进二进制 |
| `agent/` | Go 采集端：CPU / 内存 / 硬盘 / 网速 / 月流量 / Docker / TCPing |
| `scripts/` | 构建与部署脚本（含 `install-singbox-stats.sh` 一键安装脚本） |
| `docs/` | 专题文档，如 [按成员流量统计与配额管理](docs/TRAFFIC_QUOTA.md) |

## 本地开发

需要 Node 20+、pnpm、Go 1.24+。

```bash
pnpm install

# 终端 1：启动 Go 控制面（监听 127.0.0.1:8080，数据库写到 server/dev.db）
ADMIN_PASSWORD=admin123 JWT_SECRET=dev-secret pnpm dev:server

# 终端 2：启动前端，/api 会代理到上面的控制面
pnpm dev:web
```

浏览器访问 `http://127.0.0.1:5173/`。若想直接对着线上控制面调前端，`PULSE_API_TARGET=https://vps.ydiws.xyz pnpm dev:web`。

类型检查与测试：

```bash
pnpm typecheck
pnpm test:server
pnpm test:agent
```

## 构建

```bash
pnpm build:server   # 打包前端 → 同步到 server/webdist → 产出 dist-server/pulse-vps-server-linux-amd64（含 darwin-arm64）
pnpm build:agent    # 产出 dist-agent/vps-agent-linux-{amd64,arm64}、darwin-arm64
```

## 部署控制面（一台独立 VPS）

1. 上传 `dist-server/pulse-vps-server-linux-amd64` 到 `/usr/local/bin/pulse-vps-server` 并 `chmod +x`。
2. 写环境文件 `/etc/pulse-vps/server.env`（权限 600）：

   ```ini
   LISTEN_ADDR=127.0.0.1:8080
   DB_PATH=/var/lib/pulse-vps/pulse-vps.db
   ADMIN_PASSWORD=首次启动用的初始密码
   JWT_SECRET=一串随机字符串
   AGENT_DOWNLOAD_BASE=https://github.com/lyd-0718/pulse-vps/releases/latest/download
   ```

   管理员密码在网页端修改过一次之后，以 SQLite 里的哈希为准，环境变量只作为首次初始化。

3. systemd 单元 `/etc/systemd/system/pulse-vps-server.service`：

   ```ini
   [Unit]
   Description=Prism Self-Hosted Control Plane Server
   After=network-online.target
   Wants=network-online.target

   [Service]
   Type=simple
   EnvironmentFile=/etc/pulse-vps/server.env
   ExecStart=/usr/local/bin/pulse-vps-server
   Restart=always
   RestartSec=3
   MemoryMax=192M
   LimitNOFILE=65536

   [Install]
   WantedBy=multi-user.target
   ```

   然后 `systemctl enable --now pulse-vps-server`。

4. 用 Caddy 做 HTTPS 反代（DNS 把域名 A 记录指到这台机器即可自动签证书）：

   ```caddyfile
   vps.example.com {
       encode zstd gzip
       reverse_proxy 127.0.0.1:8080
   }
   ```

### 更新线上版本

```bash
PULSE_DEPLOY_HOST=root@你的主控机 pnpm deploy
```

脚本会重新构建、上传二进制、停止服务、替换文件、启动并检查 `/api/health`；旧二进制保留为 `pulse-vps-server.bak`，回滚时换回来重启即可。

## 在被监控的 VPS 上安装采集端

登录面板后在主机详情点「部署命令」复制即可，形如：

```bash
curl -fsSL https://vps.example.com/install.sh | sudo bash -s -- --server https://vps.example.com --token <节点Token>
```

安装脚本会从 `AGENT_DOWNLOAD_BASE` 拉取对应架构的静态二进制，注册为 `pulse-vps-agent` systemd 服务，默认每 2 秒上报指标、每 20 秒跑一轮拨测。采集端新版本通过 GitHub Releases 发布。

若该节点承载 AnyTLS 代理并需要按成员统计流量，需使用含 `with_v2ray_api` 标签编译的 `sing-box`，可直接通过控制面提供的一键脚本安全安装或升级（含 SHA256 校验、配置预检、原子替换与失败回滚）：

```bash
curl -fsSL https://vps.example.com/install-singbox.sh | sudo bash
```

完整架构、参数说明、GitHub Actions 编译发布流程与管理操作见 [docs/TRAFFIC_QUOTA.md](docs/TRAFFIC_QUOTA.md)。
