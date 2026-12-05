# AGENTS.md

本文件给在本仓库工作的编码 Agent 与人类贡献者提供约定和上下文。**它面向任意机器、任意 Agent harness**：文中出现的命令、路径、工具名只是示例，请按当前机器的实际情况调整（例如 DSH 沙箱才有 `scripts/env.ps1`，其他环境只要保证 Go 在 `PATH` 中即可）。改动约定时请同步更新本文件。

## 项目概览

`neoyunhu`（项目名 Neoyunhu）是用 Go + [Bubble Tea](https://github.com/charmbracelet/bubbletea) 写的云湖（Yunhu）社交平台终端客户端，支持 Windows / macOS / Linux。

- **已完成**：登录（邮箱密码 / 短信验证码 + 终端内图形验证码）、自动登录、主窗口（侧边栏 + 会话搜索 + 会话列表 + 消息历史 + 文本发送 + WebSocket 实时消息 + 历史分页 + 已读上报 + 撤回 + 多类型消息渲染 + 引用/转发/搜索/草稿同步/@ 提醒/发送中状态/图片发送/媒体缓存）、通讯录（分组 + 详情 + 搜索 + 申请处理）、社区（分区/文章/详情/Markdown/发文编辑删除/点赞收藏/评论与楼中楼）、我的页面（昵称、头像上传、资料、加好友、设置/关于/致谢/切换账号）、群资料页（按群主/管理员/成员区分菜单：群成员二级页、消息类型限制、高级管理、转让群主、机器人列表与三级权限页、机器人指令管理；退出/解散群聊）、他人主页、多账号、日志与媒体缓存、全量构建脚本。
- **下一阶段**：社区草稿/打赏/置顶、群管理（踢人/禁言、邀请进群、标签组设置、我的群昵称/进群口令编辑）、创建群聊/机器人/控制台、文件/语音/视频消息发送、消息搜索跳转、会话分组/置顶。

API 依据公开文档仓库 [`../yhchatAPI`](../yhchatAPI) 实现；本仓库的调用/实测记录见 [`docs/API_NOTES.md`](docs/API_NOTES.md)。

## 环境与常用命令

- Go **1.24+**（开发环境与 CI 目前为 go1.27.4）。依赖已 vendored，**可离线构建**，不要依赖网络下载模块。
- 如果当前 shell 里没有 `go`（例如 DSH 的 Windows 沙箱），先加载本仓库的脚本；其他环境请自行安装 Go：

```powershell
. .\scripts\env.ps1        # 仅 DSH Windows 沙箱需要
go build ./...
go vet ./...
go test ./... -count=1
```

- 单一二进制：`go build -o neoyunhu .`
- 全量构建（gofmt/vet/测试 + 12 个目标交叉编译，仅产出可执行文件到 `dist/`）：

```powershell
pwsh -File scripts\build.ps1          # Windows / PowerShell
./scripts/build.sh                    # Linux / macOS / Git Bash
```

- 修改界面后更新 UI 快照并一并提交：

```powershell
$env:UPDATE_SNAPSHOTS="1"; go test ./internal/tui -run TestViewSnapshots -count=1; Remove-Item Env:UPDATE_SNAPSHOTS
```

- **竞态检查**：CI 在 Linux 上跑 `go test -race ./...`。Windows 默认没有 gcc；若已安装 MSYS2 等工具链，可临时切换 cgo 在本地跑（路径按本机调整）：

```powershell
$env:CGO_ENABLED="1"; $env:CC="C:\msys64\mingw64\bin\gcc.exe"; $env:PATH="$env:PATH;C:\msys64\mingw64\bin"
go test -race ./... -count=1
```

## 目录结构

```
main.go                      入口：flag 解析 + Bubble Tea 启动
internal/api/                HTTP 客户端（登录、会话/消息、通讯录、社区、个人资料、群资料/成员、媒体上传）
                              + 手写 RFC6455 WebSocket（ws.go / ws_proto.go：实时消息、心跳、重连、草稿）
internal/config/             token / 设备 ID / 多账号持久化（~/.neoyunhu/config.json）
internal/logging/            日志（~/.neoyunhu/log/，按天分文件、5MB 切分、保留 7 天；主目录不可写时回退）
internal/cache/              媒体缓存（~/.neoyunhu/cache/；下载串行化、512 MiB 淘汰、拒绝本机/内网 URL）
internal/tui/                所有界面：app 根模型、登录、聊天（mainwindow + chat_overlays）、通讯录、
                             社区、我的（home）、共享侧边栏（shell）、样式、快照测试
internal/captchaimg/         图形验证码 → ANSI 半块字符渲染（含真实图片 fixture）
internal/sixel/              纯 Go DEC Sixel 编码器（图形验证码的 sixel 模式）
assets/                     应用图标源图（icon.png）与生成的多尺寸 icon.ico
tools/build/                 跨平台全量构建器（被 scripts/build.* 调用）
tools/winicon/               纯 Go 图标生成器（PNG → ICO + Windows .rsrc syso）
.github/workflows/           CI + Release + 云湖机器人通知（ci-notify.yml / ci-notify.sh）
docs/API_NOTES.md            实际调用/实测的 API 记录（协议字段、响应）
docs/VERIFICATION.md         登录里程碑独立验收报告
vendor/                      依赖（提交进仓库，用于离线构建）
```

## 代码约定

- `gofmt` 必须干净，`go vet` 必须通过；注释中英文均可，**用户可见文案使用中文**。
- **命名**：项目对外名称为 **Neoyunhu**；模块路径、二进制名、配置目录、日志名等一律小写 `neoyunhu`（或短名 `nyh`），不要出现 `NeoYunhu` / `NeoYunHu` 之类的驼峰模块名。旧名 `yhchat-tui`、`neoyhchat` 只允许出现在旧配置/环境变量迁移兼容代码和上游 API 文档引用中。
- **依赖**：不要随意新增第三方依赖。确需新增时执行 `go mod tidy && go mod vendor`，并提交 `go.mod`、`go.sum`、`vendor/`。
- **布局**：所有界面用 `internal/tui/layout.go` 的 `screenChrome*`（顶部标题栏 + 分隔线 + 内容 + 底部快捷键栏），必须铺满终端；新增页面要同时接入 App 的 screen/路由/View 和 `TestViewFitsTerminal` 的尺寸集合。
- **样式**集中在 `internal/tui/styles.go`，不要在 View 里内联颜色。
- **文本宽度**：单行文本进终端前必须考虑宽度一致性。emoji 修饰序列（肤色/ZWJ/变体选择符）、Unicode 行分隔符、Tab、零宽格式字符（bidi 控制符、组合符等）会让终端实际宽度与 lipgloss 不一致，进而使整帧多行/错位；统一用 `sanitizeDisplayText` / `sanitizeDisplayLines` 归一化。
- **宽度计算**：布局里的宽度必须用 `displayWidth` / `displayWidthRune` / `padLine` / `truncate` / `truncateDisplay`，**不要直接使用 `lipgloss.Width`**（`internal/tui/displaytext.go` 里判断零宽字符的地方除外）。原因见下方 Windows 兼容条目；快照测试默认在窄字符模式（与普通终端一致）下比较。
- **Bubble Tea textinput 的 placeholder 必须是 ASCII**：CJK placeholder 会触发 upstream 渲染 NUL 字节的 bug。
- **输入归一化**：Windows 控制台的非 BMP 字符（如 emoji）会以两条 UTF-16 代理对 KeyMsg 到达，由 `App.normalizeKey` 合并；新增输入入口必须经过 `App.Update` 的 KeyMsg 归一化，不能直接处理原始按键。
- **实时消息**：统一由 `internal/api.WSClient` 产生 `WSEvent`，App 通过 `wsEventMsg{ws: client, ...}` 转发给聊天模型；`wsEventMsg` 必须携带来源 client，App 只处理当前连接的事件/关闭信号。测试中必须设置 `app.wsEnabled=false`，禁止建立真实 WebSocket 连接（WS 层测试使用本地假 TCP 服务器）。
- **时间**：涉及显示时间必须用 `timeNow` / `timeLocation`（`internal/tui/mainwindow.go`），测试会冻结时间以保证快照确定性。
- **鼠标**：`main.go` 用 `tea.WithMouseCellMotion()` 开启；各页面与聊天 overlay 在 Update 里处理 `tea.MouseMsg`，命中测试用 `shell.go` 的 `mouseBodyLocal` / `standardColumns` / `isLeftClick` / `wheelDelta`；overlay 支持右键关闭。新增可点击区域要同步补 `mouse_test.go`。
- **API**：新增/修改 API 调用时同步更新 `docs/API_NOTES.md`，并在 `internal/api/*_test.go` 补 protobuf fixture 测试。不要修改 `internal/api/proto.go` 中已验证的 UserInfo 解码语义（字段号/类型以 `../yhchatAPI/src/full.proto` 为准）。
- **缓存目录状态**：`internal/cache` 的后台清理 `PruneAsync` 在调用时解析目录快照，后台只使用该快照；测试必须用 `useTempCache`（其 cleanup 会等待后台清理结束）。新增直接调用 `PruneAsync` 的测试也要在结束前 `waitForAsyncPruneForTest()`，否则 `-race` 会报数据竞争。

### 应用图标（Windows）

- 图标源图是 `assets/icon.png`（正方形 PNG，推荐 1024×1024，至少 256×256，透明背景）；不要手工编辑 `.ico` / `.syso`。
- 替换源图后运行 `go generate ./...`（即 `go run ./tools/winicon`）重新生成 `assets/icon.ico` 和仓库根目录的 `rsrc_windows_{386,amd64,arm64}.syso`，并一并提交；`.syso` 必须放在 `main` 包目录，文件名后缀让 Go 只在对应 Windows 目标构建时链接，Linux/macOS 构建自动忽略。
- `tools/winicon` 是纯标准库生成器（COFF/.rsrc 写入部分派生自 MIT 许可的 [akavel/rsrc](https://github.com/akavel/rsrc)，许可见 `tools/winicon/internal/LICENSE-rsrc.txt`）；不要用 `-ldflags` 或 PE 后处理来加图标。
- 新增/修改图标后，Windows 产物会多出 `.rsrc` 段；需要确认时可用 `debug/pe` 检查 `.rsrc` 段与 `RT_ICON`/`RT_GROUP_ICON` 资源，避免生成空图标。

### Sixel 图片显示

- 首次启动（配置里没有 `imageProtocol`）会先问用户选**纯文本**还是 **Sixel**；选择写入 `~/.neoyunhu/config.json` 的 `imageProtocol`（`text` / `sixel`）。默认纯文本始终可用，不要求终端支持 sixel。
- `internal/sixel` 是纯 Go 编码器：验证码用固定的 6x6x6 调色板 + RLE；全屏查看器用基于图片实际颜色的自适应调色板（≤256 色：颜色少时逐色精确匹配，颜色多时 median cut），不要退回固定色阶（会导致明显色差）。sixel 只用于两处：登录验证码，以及选中图片消息后按 `b` 打开的全屏图片查看器；**不要**把 sixel DCS 再放回会滚动的消息区——位图不随文字滚动，重绘/裁切会把界面弄乱（曾出现过消息区花屏、侧栏重影）。
- VS Code 集成终端的 Sixel 图层会在 alt screen 切换/重绘时与新 TUI 混合，造成花屏；检测到 `TERM_PROGRAM=vscode` 时查看器改用**单帧静态 Sixel**（像最早的版本一样只画一次、按 Enter/q 返回，不重绘；不支持缩放/平移）；设置 `NEOYUNHU_FORCE_SIXEL=1` 可强制进入可交互 Sixel 模式（VS Code 里可能花屏）。
- 全屏查看器用 Bubble Tea 的 `tea.Exec` 临时释放终端（`internal/tui/image_viewer.go`）。Sixel 模式用原始模式键盘输入：**同步**读取按键（不要在后台起 goroutine 读 stdin，否则它会在查看器退出后继续偷走 Bubble Tea 的输入，表现为界面卡死/按键一次性乱入）；Windows 按 Windows Terminal 的 sixel 虚拟单元格 10x20、其他系统按 8x16 生成画布（不要再发 `CSI 16 t` 探测并等响应，Windows 终端下容易阻塞/抢输入）。把图片按 fit 比例画到黑色画布上（降采样用区域平均，放大用最近邻），整屏重发一块 sixel 画布避免残影；`+/-` 缩放、方向键或 `hjkl` 移动**视口**（按上/左键看更上/左的内容，画面反向移动）、`0` 重置、`q`/Enter 返回，连续按键会先合并处理再重绘；退出前清屏并短暂等待，避免终端还在处理大图时立刻切回 alt screen。纯文本模式显示放大的半块图（静态，Enter 返回）。画布使用平台对应的单元格像素，避免右侧/下方大片黑色留白。
- 聊天图片异步加载：`internal/tui/chat_images.go` 用媒体缓存下载/解码并降采样，按 URL 缓存在 `chatImages`；消息加载和 WS 推送后触发预取，加载完成递增 `msgVersion` 重绘。内联缩略图无论选哪种协议都用 `captchaimg.Render` 画半块字符（最多 12 行），加载中显示占位提示。
- DCS 行仍不能被当作普通文本处理：`padLine` 和 `screenChrome` 会跳过含 `ESC P` 的行；`vendor/github.com/charmbracelet/bubbletea/standard_renderer.go` 有本地补丁，对含 DCS 的行不做宽度截断、也不追加 erase-to-right（验证码用）。`go mod vendor` 会覆盖该补丁，升级 Bubble Tea 时要重新应用。
- 纯文本模式的渲染路径（`captchaimg.Render`）和快照测试保持不变。

### Windows / Console Host 兼容

Windows 老版 Console Host（conhost.exe）与普通终端行为不同，以下几条必须保持：

- `vendor/github.com/charmbracelet/bubbletea/key_windows.go` 有本地补丁：Console Host 的 window-buffer-size 事件报告的是含 scrollback 的缓冲区尺寸，补丁改为查询可见窗口尺寸。`go mod vendor` 会覆盖此补丁；升级 Bubble Tea 时要确认上游已修复或重新应用。
- 实际运行会在底部预留 1 行（`tui.SetTerminalHeightInset(1)`）：帧正好填满窗口时 Console Host 会向上滚动一行，导致标题栏/提示栏错位。测试不设置该 inset，快照保持全高。
- Console Host 配 CJK 字体时，East Asian Width 为 `A` 的字符（`…`、`·`、`●`、`→`、弯引号、西里尔字母等）按 2 格渲染，而 lipgloss 按 1 格算；box drawing / block 字符（`─`、`│`、`▌`、`█`）仍是 1 格。整行会因此折行并滚动 alt screen，导致标题栏丢失、后续重绘错位。启动时 `tui.DetectConsoleWidthMode` 探测并调用 `tui.SetConsoleWidthMode`，布局用 `displayWidth` 系列函数补偿。`internal/tui/eastasianwidth.go` 是 Unicode East_Asian_Width 数据表，升级 Unicode 数据时需重新生成。
- 这些平台差异由启动探测处理，**不要写死只在 Windows 生效的布局假设**；普通终端（Windows Terminal / macOS / Linux）应保持与 lipgloss 一致的窄字符宽度。

## 测试约定

- **全部离线**：用 `internal/tui/helpers_test.go` 的 httptest mock server 与 `internal/api` 里的本地假 WebSocket 服务器；**禁止在测试中访问真实服务**。修改 `internal/cache` 时同步补下载串行化、URL 校验与容量清理测试。
- **凭据**：真实账号的 token / 密码 / 短信码绝对不能出现在测试、日志、提交里；测试使用假 token（如 `test-token-1`）。
- **快照**：界面变更必须同步 `internal/tui/testdata/snapshots/*.txt`（纯文本，`TestViewSnapshots` 逐字节比较；缺失即失败，需用 `UPDATE_SNAPSHOTS=1` 显式重建）。
- **提交前必须全绿**：`gofmt -l main.go internal tools` 为空、`go vet ./...` 通过、`go test ./... -count=1` 通过；有条件时再跑 `go test -race ./...`。

## 安全

- 不提交 token / 密码 / 个人配置；`dist/`、`.gopath/`、`.gocache/`、`.gomodcache/`、`_tools/` 已在 `.gitignore`。
- 运行时 token 只保存在 `~/.neoyunhu/config.json`（Unix 下 0600；Windows 权限位不生效，依赖 `%USERPROFILE%` 的目录 ACL；自定义 `-config` 路径需自行保护），不打印到 UI/日志。**不保存手机号，也不在界面回填/显示手机号**（含掩码形式），手机号只在当前登录请求中使用。
- 测试/文档只允许使用保留示例号 `13800000000`、`13800001234`（掩码 `138****1234`）；禁止把真实账号的手机号、邮箱、token 复制到任何文件、快照或提交信息（`internal/privacycheck` 测试会扫描仓库）。
- 日志不得写入 token、消息正文或文件内容（当前只记录 HTTP 方法/路径/状态/耗时与 WS 生命周期/命令名）；媒体缓存只保存公开 CDN 内容。
- emoji 输入/发送已支持；显示效果取决于终端字体（缺字形时可能显示为方块）。

## Git 约定

- **提交身份**：以当前仓库本地 git 配置（`git config user.name` / `user.email`）为准，不要擅自修改、伪造作者/邮箱，也不要在仓库文档里记录具体身份信息；新克隆按仓库所有者指定的本机配置即可。
- **提交签名（仅仓库所有者本机）**：签名只在仓库所有者自己的机器上要求（本机开启 `commit.gpgsign=true`、配置 `user.signingkey`，提交用 `git commit -S` 等）。**不要要求其他贡献者、其他机器上的 Agent 签名**，也不要因为对方未配置签名密钥而拒绝、改写其未签名提交；签名密钥只配置在所有者本机，仓库文档里不要记录具体身份或密钥信息。
- 提交信息使用英文 Conventional Commits：`feat:` / `fix:` / `docs:` / `test:` / `build:` / `ci:` / `chore:`。
- 每个可工作的里程碑提交一次；提交前确认 `git status` 只包含本次改动，不要提交构建产物、临时探针、截图中间文件。

## CI（GitHub Actions）

- 工作流 [`.github/workflows/ci-notify.yml`](.github/workflows/ci-notify.yml)，通知脚本 [`.github/workflows/ci-notify.sh`](.github/workflows/ci-notify.sh)。
- 触发：push 到 `main` / `master`、`v*.*.*` tag、PR、手动 `workflow_dispatch`。分支 push 成功/失败会推送云湖 **Snapshot** 通知（「最近提交」最多 5 条，且不追加「以及另外 N 条提交」提示）；tag 构建发布 Release（12 个常规产物 + 3 个 Win7 兼容产物 + `SHA256SUMS`）并推送 **Release** 通知；PR 只跑检查与构建、不发通知。
- Release 需要仓库 Secrets：`YHCHAT_BOT_TOKEN`、`YHCHAT_RECV_ID`、`YHCHAT_RECV_TYPE`（`user` / `group`）；未配置时通知步骤直接跳过，不影响发布。
- 所有 `run:` 步骤显式使用 `shell: bash`：GitHub 默认 shell 是 `bash -e`（不带 `pipefail`），`cmd | tee log` 会把失败退出码吞成 0。
- `go test` 在 Linux 上用 `-race -covermode=atomic`；提交前在本地能跑 `-race` 时尽量先跑。
- Win7 兼容产物由 [go-legacy-win7](https://github.com/thongtech/go-legacy-win7) 构建：工具链版本与 SHA-256 固定在工作流里，升级 Go 时两处一起改，不要去掉 `GOTOOLCHAIN=local` 与校验；解压后需先定位 GOROOT 再调用 `$GOROOT/bin/go`。调用 `go build` 时必须把 `GOOS`/`GOARCH` 作为环境变量传给命令（只赋给 shell 变量不会生效，否则会按宿主 linux/amd64 编译出 ELF 却命名为 `.exe`）；`Validate Windows executables` 步骤会用 MZ 魔数校验所有 `.exe`，不是 PE 就直接失败。

## 版本号与发布

- 版本号有三种来源：
  - **开发默认**：`internal/tui/version.go` 的 `Version`（不注入 ldflags 时显示，例如 `0.1.0-dev`）；
  - **本地/无 tag 构建兜底**：`tools/build` 的 `devBaseVersion`，生成 `<devBaseVersion>+<commit>`（工作区脏再加 `-dirty`）；它必须和 `internal/tui/version.go` 保持一致，`TestDevBaseVersionMatchesTUI` 会检查；
  - **Release**：git tag `vX.Y.Z`，CI 取 tag 去掉 `v` 作为版本（显式传入，不追加 dirty）；CI 分支 Snapshot 构建用 `dev-<short sha>`。
- 当前开发基数 `0.2.0-dev`；`v0.1.0` 已发布。本地构建只有在 HEAD 正好是版本 tag 时才显示 tag 版本（如 `0.1.0`），否则显示 `<devBaseVersion>+<commit>`（工作区脏再加 `-dirty`），不会使用 `git describe` 的 `v0.1.0-1-gabc1234` 形式。
- **该改就改**：每次发布 `vX.Y.Z` 之后，主动把开发基数提升为下一个计划版本（0.x 阶段用 `X.(Y+1).0-dev`，例如 `0.1.0` 发布后改成 `0.2.0-dev`；只发补丁则用 `X.Y.(Z+1)-dev`），同时更新 `internal/tui/version.go` 与 `tools/build/main.go` 并说明变更，不需要每次单独询问用户。
- 发布方式：`git tag vX.Y.Z && git push origin vX.Y.Z`；tag 需符合 `v*.*.*` 才会触发 Release 工作流（`v1.2.3-rc.1` 这类预发布 tag 也匹配）。

## 参考

- 上游 API 文档：`../yhchatAPI/src/api/v1/*.md`、`../yhchatAPI/src/full.proto`、`../yhchatAPI/src/api/wss/`
- 本项目 API 实测记录：[`docs/API_NOTES.md`](docs/API_NOTES.md)
- 登录里程碑独立验收报告：[`docs/VERIFICATION.md`](docs/VERIFICATION.md)
