# Daily Tools

Daily Tools 是一个轻量级 Windows x64 原生桌面工具箱，使用 Go 和 MyGo 构建，涵盖安全验证、Codex 协议排查与代理网络工具。

## 功能概览

| 分类 | 工具 | 说明 |
| --- | --- | --- |
| 安全 | 2FA 验证器 | Base32 密钥 / TOTP 链接动态码生成、核对，Windows DPAPI 加密保存账户 |
| 开发 | Codex 协议 | 只读解析本机 Codex SQLite 日志，分析对话是否使用 WebSocket / HTTP |
| 网络 | 订阅转换 | Base64 / Clash YAML / 节点链接解析、筛选、TLS 指纹探测与导出 Donut JSON / TXT |
| 网络 | IP 检测 | 系统代理出口检测与公网 IP 查询，离线 GeoIP + 多源情报评分 |
| 网络 | 固定出口 | 读取 Clash Verge Rev 配置，管理多跳链式固定端口并写入全局 `Script.js` |
| 系统 | 数据与设置 | 统一数据目录迁移、离线 GeoIP 与 Xray 内核一键下载、应用自更新 |

## 直接使用

下载 Release 产物（`Daily-Tools-windows-amd64.exe`）或本地构建的 `dist/Daily Tools.exe`，双击即可运行，无需安装 Go、Node.js 或其他运行时。按 `Ctrl+K` 搜索工具，按 `Enter` 打开首项。

> 离线 GeoIP 数据库（`GeoLite2-City.mmdb` / `GeoLite2-ASN.mmdb`）与可选的 `xray.exe` 未打进 EXE；首次使用可在「数据与设置」或页面顶部提示条中**一键自动下载**。

## 从源码构建

### 环境要求

- Windows x64
- Go `1.27.3` 或更高版本
- PowerShell（`pwsh` 或 Windows PowerShell）
- 首次拉取依赖和 MyGo CLI 需要联网

### 构建步骤

```powershell
# 1. 克隆仓库
git clone https://github.com/txysyc/Daliy-Tools.git
cd Daliy-Tools

# 2. 开发调试运行
go run .

# 3. 运行全部测试与静态检查
go test ./... -count=1
go vet ./...

# 4. 一键校验并构建发布 EXE
.\build.ps1
```

`.\build.ps1` 会依次执行：
1. 校验 `mygo.json` 与 `CHANGELOG.md` 首项版本号一致
2. 运行 `go mod verify`、`go test ./... -count=1`、`go vet ./...` 与 `mygo vet .`
3. 编译 `windows/amd64` 单文件可执行程序
4. 核对 Windows 版本元数据与 `docs/THIRD-PARTY.txt` 第三方许可清单
5. 输出成品到 `dist/Daily Tools.exe` 并打印 SHA-256 校验值

## 数据目录与自更新

**程序与数据分离。** 应用数据默认存放在 `%LOCALAPPDATA%\DailyTools\`：
- `accounts.vault`：2FA 已保存账户（Windows DPAPI 加密）
- `geoip/`：离线 `GeoLite2-City.mmdb` 与 `GeoLite2-ASN.mmdb`
- `bin/xray.exe`：可选的 Xray 内核（仅「订阅转换」批量检测节点 IP 时需要）
- `config.json`：记录自定义数据目录位置

你可以在软件左下角 **「数据与设置」** 中一键将数据目录迁移至其他磁盘，迁移过程会进行 SHA-256 校验并实时生效。

**应用自更新：** 在 **「数据与设置 → 应用更新」** 点击「检查更新」，检测到 GitHub Releases 新版本后支持下载、SHA-256 校验、原地替换并自动重启（仅对编译后的 EXE 生效，`go run .` 开发模式不支持原地替换）。

## 自动发布（GitHub Actions）

仓库已配置 [.github/workflows/release.yml](.github/workflows/release.yml)。推送与 `mygo.json` 版本号一致的 `vX.Y.Z` 标签时，GitHub Actions 会在 `windows-latest` 自动运行测试与 `.\build.ps1`，并发布包含以下资产的 Release：
- `Daily-Tools-windows-amd64.exe`
- `SHA256SUMS.txt`

示例：

```powershell
git tag v0.1.0
git push origin v0.1.0
```

## 项目资料

- [使用指南](docs/guide.md)：程序内嵌同一份内容
- [开发与发布](docs/development.md)：项目结构、工具接入、版本规则和排查指南
- [版本记录](CHANGELOG.md)：各版本变更说明
- [第三方许可](docs/THIRD-PARTY.txt)：也可在「关于」页面离线查看
