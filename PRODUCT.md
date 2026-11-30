# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

- **Primary user:** The VPS owner (solo operator) managing 4 personal VPS servers, checking the dashboard from desktop and mobile browsers.
- **Unauthenticated visitors (incidental):** The console runs in `private` mode, so anyone who lands on `vps.ydiws.xyz` without logging in sees only a login gate. A `masked` mode (IP addresses redacted, read-only overview) still exists as an owner-selectable setting.

## Product Purpose

Provide a single, customizable personal monitoring console for a handful of VPS instances that stays completely isolated from the monitored servers themselves. Success means the owner can open `vps.ydiws.xyz` at any time and immediately complete four core jobs:

1. Scan online status, CPU/memory/disk health, real-time Rx/Tx throughput, and remaining monthly traffic quota across all servers.
2. Diagnose multi-ISP (电信 / 联通 / 移动) network latency across seven China regions plus external site availability (including the owner's existing services such as `sub.ydiws.xyz`).
3. Inspect Docker container health and per-container CPU/memory usage on each host.
4. Track VPS renewal expiry countdowns, provider specs, direct renewal links, and normalized monthly/annual holding costs.

## Positioning

Unlike monitoring stacks that live on one of the monitored hosts (and go dark with it) or heavy multi-tenant SaaS tools, Prism runs as one statically compiled Go binary (embedded React frontend, SQLite in WAL mode, WebSocket push, alert engine, server-side HTTP prober) on a dedicated small VPS that monitors nothing but the fleet, paired with a single-binary pure-Go push agent (`CGO_ENABLED=0`) on each host. That gives architectural isolation, no per-request quotas, and full code-level customization.

## Operating Context

- **Hosting & isolation:** The control plane runs on a dedicated 1 vCPU / 1 GB Debian VPS behind Caddy (automatic HTTPS) on custom domain `vps.ydiws.xyz` (Cloudflare DNS, DNS-only / grey cloud). The same host also runs unrelated services of the owner's; Prism must never touch their ports, Caddy sites, or DNS records.
- **Runtime:** Live data only. Agents push every 2 seconds, the server fans out over WebSocket, the frontend falls back to HTTP polling when the socket drops. There is no demo mode.
- **Agent lifecycle:** Each VPS runs `pulse-vps-agent` (Linux `amd64`/`arm64`) installed via `/install.sh` with a per-node bearer token (stored SHA-256 hashed in SQLite), pushing host metrics, Docker stats via `/var/run/docker.sock`, and TCPing/HTTP probe results (23 lines: seven China regions × three carriers plus two overseas anycast baselines) on an interval.
- **Admin access:** One owner password, stored as a PBKDF2-SHA256 salted hash in SQLite and changeable from the Settings page; changing it rotates the session signing secret and invalidates older logins. Admin actions: add/edit/delete nodes, rotate tokens, manage probe targets, edit site settings and alert channels.

## Capabilities and Constraints

### Confirmed Capabilities
- **Host telemetry:** Real-time CPU, load average, memory/swap, disk, uptime, Rx/Tx bandwidth speed, TCP connections and process count, with 1-minute history retained 30 days (`1h` / `6h` / `24h` / `7d` / `30d` views).
- **Monthly traffic quota accounting:** Reboot-safe cycle byte tracking per node on the primary public interface, configurable monthly GB limit, reset day 1–31, 1000/1024 base, Rx/Tx/max accounting mode, and one-click calibration against the provider's panel.
- **Docker container monitoring:** Per-node container inventory, status, CPU percentage, and memory usage/limit.
- **Dual-perspective probing:** VPS-side TCPing/HTTP latency and loss across three carriers and seven regions reported by agents (with per-minute carrier averages kept in history), plus server-side external HTTP availability probes every 2 minutes.
- **Availability history:** Per-day uptime of every host (sampled every 10 s; silent for more than 45 s counts as down, dated from the last report) and every external site, kept 120 days and shown as a small strip of daily bars on each host card (30 days), on the host page (60 days) and beside each external site (90 days), with the start and end of each incident on hover. The owner rejected a separate status page for this on 2026-11-30: availability belongs on the things it describes, as one small strip. Time when the control plane itself was not running, or when every healthy host went silent at the same moment (the control plane's own network), is recorded as no data, never as host downtime.
- **Traffic forecast:** Projection of each host's usage to the end of its cycle, from the average of the last full days (cycle average until three days exist), with the date the quota would run out when that is before the reset.
- **Certificate expiry:** The TLS certificate of each HTTPS external site is read during the regular probe; days left, expiry, hostname mismatch and untrusted issuers are surfaced beside each site on the probes page.
- **Alerts (server-side only):** The Go control plane still carries a Telegram / Feishu / webhook alert engine, but the owner removed its settings panel from the UI on 2026-11-29 as not useful; do not re-add alert configuration to the console unless asked.
- **Asset & billing ledger:** Provider, region, specs, price, currency conversion (`CNY` / `USD` / `EUR`), billing cycle normalization, auto-renew status, direct renewal/console link, notes, and expiry countdown.

### Hard Constraints
- **Tiny host budget:** The control plane shares a 1 vCPU / 1 GB machine (systemd `MemoryMax=192M`). Server RSS stays in the tens of megabytes; no background job may grow unbounded.
- **Coexistence:** Never modify the other services, Caddy sites, ports, or DNS records that share the control-plane host or the owner's Cloudflare zone.
- **Deployment gate:** Production rollouts (binary swap and service restart) happen only with the owner's go-ahead; the previous binary is kept for rollback.

### Open / Undecided Product Facts
- **Brand name:** `Prism` (棱镜), chosen 2026-11-29 to replace the working name PulseVPS; the mark is a gradient glass prism splitting one white beam into the three carrier colours. Binary and service names (`pulse-vps-server`, `pulse-vps-agent`) and the GitHub repo keep the old slug on purpose.
- **Latency-based alerting:** Alerts cover availability, traffic, and expiry; alerting on three-carrier latency or loss thresholds is not built and remains undecided.
- **Remote control actions:** Whether to keep the console strictly read-only or add remote container/host actions later is undecided.

## Brand Commitments

- **Working name & domain:** `Prism` (`vps.ydiws.xyz`), Chinese primary UI copy (`zh-CN`).
- **Owner-pinned interface constraints (binding):** Light-mode Apple Liquid Glass visual direction (no dark mode); left-sidebar admin-console layout; host detail and settings as full pages, not drawers; no 1px borders or divider lines, depth comes from tonal layering only; one soft diffused multi-hue gradient background with no visible color boundaries and no user-facing theme picker; no high-frequency stripe backgrounds behind glass panels.

## Evidence on Hand

- **Working full-stack implementation in production:** Frontend (`src/`), shared API types (`shared/types.ts`), Go control plane (`server/`), pure-Go agent (`agent/`), and build/deploy scripts (`scripts/build-server.sh`, `scripts/build-agent.sh`, `scripts/deploy-server.sh`), live at `vps.ydiws.xyz` with four real hosts reporting.
- **Verified live data:** Four hosts (DMIT Los Angeles, 白猫云 Hong Kong CN2, AaITR Verizon residential, 六六云 US-West GIA) online with 23/23 probe lines reporting.
- **Absences (do not fabricate):** No customer testimonials, SLA guarantees, or multi-user support.

## Product Principles

1. **Isolation first:** The monitoring plane lives on its own host, independent of every monitored VPS, so a host outage is immediately visible rather than silencing the monitor.
2. **At-a-glance clarity over dashboard bloat:** Designed for a handful of personal nodes—surface live status, speed, quota, containers, latency, and expiry cleanly without enterprise-monitoring noise.
3. **Light footprint:** Keep server memory, SQLite write volume, and Go agent CPU/RAM overhead minimal so the stack stays comfortable on 1 GB hosts.
4. **Safe defaults with instant owner control:** Private by default; the authenticated owner gets full node, probe, alert, and asset management in one place.
