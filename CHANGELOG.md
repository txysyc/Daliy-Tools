# 版本记录

## [0.1.0]

首个正式版本，面向 Windows x64，基于 Go 与 MyGo `v1.0.0-beta.16` 构建，以单个免安装 EXE 交付。

- **桌面工具箱与树状导航**：按分类以可折叠树状目录展示工具（`安全` / `开发` / `网络`），支持 `Ctrl+K` 搜索自动展开与 `Enter` 快速打开，使用指南、版本信息与第三方许可内嵌在程序中。
- **2FA 验证器**：支持 Base32 密钥与 `otpauth://totp/` 链接，自动换码、倒计时、复制与核对当前动态码；可按需保存账户，支持搜索、切换、重命名与删除，账户数据由 Windows DPAPI 加密。
- **Codex 协议分析**：以只读方式解析本机 `logs_2.sqlite` / `state_5.sqlite`，区分 WebSocket、HTTP/SSE、混合/回退及异常状态，识别内部子代理与审查线程并区分日志过期与无记录。
- **网络工具组（共享状态）**：集成「订阅转换」（解析、筛选、TLS 指纹探测与导出 Donut JSON / TXT）、「IP 检测」（系统代理出口与公网 IP 多源情报评分）与「固定出口」（Clash Verge `Script.js` 多跳链式管理）。
- **数据与设置**：统一数据目录管理（`%LOCALAPPDATA%\DailyTools\`），支持跨盘安全迁移（`accounts.vault` / `geoip` / `bin/xray.exe`）并热切换生效。
- **离线组件一键下载**：支持离线 GeoIP 数据库（`GeoLite2-City.mmdb` / `GeoLite2-ASN.mmdb`）缺失检测、自动下载与 MMDB 校验，以及可选 Xray 内核（`xray.exe`）一键下载与 PE 头校验。
- **应用自更新与自动发布**：支持在「数据与设置」中检查 GitHub Releases 新版本、自动校验 SHA-256 与 PE 头、原地替换并重启；推送 `vX.Y.Z` 标签可自动触发 GitHub Actions 构建并发布 Release 与 `SHA256SUMS.txt`。
