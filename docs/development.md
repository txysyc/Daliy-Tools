# 开发与发布

## 本地运行

使用 Windows x64 和 Go 1.27.3。MyGo 版本由 `go.mod` 锁定。首次安装依赖及获取 MyGo 命令行工具需要网络。运行应用本身无需联网。

在项目根目录使用 PowerShell。

```powershell
go run .
go test ./... -count=1
go vet ./...
.\build.ps1
```

发布脚本校验版本、模块校验和、全部测试和静态检查，随后使用与 Go 模块相同版本的 MyGo CLI 编译。先在 `.cache/mygo/windows-amd64` 检查 Windows 元数据及许可清单，再复制到 `dist/Daily Tools.exe` 并比较 SHA-256。发布时只分发这一个文件。

## 版本管理

`mygo.json` 的 `version` 是唯一版本来源。应用在编译时嵌入此配置，Windows 文件属性也使用它。版本采用三段非负整数，不带前导零。Windows 数字版本的第四段固定为 0。

初始版本为 0.1.0。日常开发、修复、测试和重复构建均不会自动升级版本。需要变更时，先提出建议版本、变更范围和兼容性影响，得到项目所有者确认后再修改配置和版本记录。不要把内部试编译当作新版本。

脚本会拒绝不合法的版本号、与版本记录首项不一致的配置，以及文件版本或产品版本不匹配的构建。框架依赖版本与应用版本相互独立。

## 项目级 MyGo 技能

项目通过 [MyGo 官方 CLI](https://github.com/egoist/mygo/blob/v1.0.0-beta.16/docs/cli.md#mygo-install-skills) 安装与当前依赖 `v1.0.0-beta.16` 一致的技能。它们仅供开发使用，不会随 EXE 分发。

- [mygo-skills](../.agents/skills/mygo-skills/SKILL.md) 入口按当前 `go.mod` 锁定的 MyGo 版本动态加载 `maintenance` / `native-modules` / `automation` 等指南。

更新框架后可在项目根目录执行以下命令。官方命令会覆盖内置技能的同名文件，请将项目特有的维护说明保留在此文档中。

```powershell
$mygo = go list -m -f '{{.Version}}' github.com/egoist/mygo
go run "github.com/egoist/mygo/cmd/mygo@$mygo" install-skills .
```

## 增加一个工具

1. 在 `internal` 下新建工具包。尽量分开计算逻辑、界面和系统调用。平台专用代码放在带平台后缀的文件中。
2. 在 `main_windows.go` 组装依赖，参照 `authTool` 构造一个 `shell.Tool` 并传给 `shell.New`。第一个工具是默认页。ID 必须唯一并保持稳定。
3. 设置名称、分类、搜索关键词、SVG 图标、`GroupIcon`（可选分类图标）和视图函数。分类按首次出现顺序以可折叠树形目录展示。侧栏只管理工具入口，账户等业务数据放在工具页内。
4. 有临时状态时实现 `Leave`，清理输入或停止后台工作。切换工具、打开指南或关于页面时会调用它。搜索或重复点击当前工具不会触发离开。
5. 更新使用指南、测试和必要的许可信息。仅在需要变更图标时运行 `go run ./cmd/icon`。

| 位置 | 职责 |
| --- | --- |
| `internal/shell` | 侧栏、分类、搜索、页面切换、指南和关于 |
| `internal/kit` | 共享配色、按钮、文字和图标 |
| `internal/authui` | 验证器界面、账户选择、保存和核对 |
| `internal/codexui` | Codex 对话传输协议分析界面与筛选 |
| `internal/codexws` | Codex 日志只读读取（Windows `winsqlite3.dll`）与 WS/HTTP 分类 |
| `internal/donut` | 订阅解析、TLS 指纹探测、MMDB 读取、IP 情报评分与 Clash Verge 脚本生成 |
| `internal/donutui` | 订阅转换、IP 检测、固定出口三个共享状态原生 UI 页面 |
| `internal/appdata` | 统一数据目录（`accounts.vault`、`geoip/`、`bin/xray.exe`）与安全迁移 |
| `internal/settingsui` | 「数据与设置」页面（应用更新、数据目录迁移、GeoIP 与 Xray 管理） |
| `internal/updater` | GitHub Releases 检查更新、SHA-256 校验、Windows 原地替换与重启 |
| `internal/totp` | 时间动态码、配置解析和标准测试向量 |
| `internal/vault` | Windows 用户加密、并发写入保护与文件替换 |

## 自动发布工作流

推送符合 `vX.Y.Z` 格式的标签（如 `v0.1.0`）会触发 `.github/workflows/release.yml`：

1. 在 `windows-latest` 校验标签与 `mygo.json` 版本号一致。
2. 运行 `.\build.ps1` 完成测试、静态检查、编译、元数据与许可核对。
3. 生成无空格发布文件名 `Daily-Tools-windows-amd64.exe` 与 `SHA256SUMS.txt`。
4. 从 `CHANGELOG.md` 提取对应版本说明并创建/更新 GitHub Release。

## 验收与排查

- 运行 `go test ./...`。桌面测试使用模拟剪贴板和示例密钥，持久化测试写入独立临时目录，不依赖真实账户。
- 需要界面预览时，将环境变量 `DAILY_PREVIEW` 设为已存在的可写目录，执行 `go test . -count=1`，再清除该变量。请勿使用真实密钥作为测试样例。
- 复核默认和最小窗口下的导航、搜索、账户选择、换码及离开工具后的清理。确认单独运行 EXE 时可以打开指南和关于页面。
- 如果 EXE 正在运行，先正常退出再发布。保存测试依赖支持文件替换的 Windows 临时目录。
- 升级依赖时，一并检查对应模块的许可证原文和 `docs/THIRD-PARTY.txt`。程序内嵌许可清单，构建会核对实际链接的模块名和版本。
