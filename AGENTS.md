# AGENTS.md

本文件给在本仓库工作的编码 Agent（以及人类贡献者）提供约定与上下文。改动约定时请同步更新本文件。

## 项目概览

`neoyunhu`（项目名 Neoyunhu）是云湖（Yunhu）社交平台的终端客户端，Go + [Bubble Tea](https://github.com/charmbracelet/bubbletea) 实现，支持 Windows / macOS / Linux。

当前里程碑：

- **已完成**：登录（邮箱密码 / 短信验证码 + 终端内图片验证码渲染）、自动登录、主窗口（侧边栏 + 会话搜索 + 会话列表 + 消息历史 + 发送文本 + **WebSocket 实时消息** + 历史分页 + 已读上报 + 撤回 + 多类型消息渲染 + 引用回复/转发/消息搜索/草稿同步/@ 提醒/发送中状态/图片发送/媒体缓存）、通讯录（好友/群/机器人分组 + 详情 + 搜索 + 申请处理）、社区（分区/文章列表/文章详情/Markdown 渲染/发文章/编辑/删除文章/点赞/收藏/发评论/楼中楼回复/评论点赞删除）、我的页面（修改昵称、头像上传、个人资料查看与修改、添加好友、设置/关于/切换账号）、群资料/群成员页、他人主页、多账号、日志与本地媒体缓存、全量构建脚本。
- **下一阶段**：社区文章草稿/打赏/置顶、群管理（踢人/禁言/改群资料）、创建群聊/机器人/控制台、文件/语音/视频消息发送、消息搜索跳转原消息、会话分组/置顶。

API 依据公开文档仓库 [`../yhchatAPI`](../yhchatAPI) 实现；本仓库的实际调用/实测记录见 [`docs/API_NOTES.md`](docs/API_NOTES.md)。

## 环境与常用命令

- Go **1.24+**（开发环境与 CI 均为 go1.27.4）；依赖已 vendored，**可离线构建**，不要依赖网络下载模块。
- Windows 沙箱会话先加载环境变量（Go 不一定在 PATH 中）：

```powershell
. .\scripts\env.ps1
go build ./...
go vet ./...
go test ./... -count=1
```

- 单一二进制构建：`go build -o neoyunhu .`
- 全量构建（检查 + 测试 + 12 个目标交叉编译，只产出可执行文件）：

```powershell
pwsh -File scripts\build.ps1          # Windows
./scripts/build.sh                    # Linux / macOS / Git Bash
```

- UI 快照测试更新（修改界面后必须执行并提交变更的快照）：

```powershell
$env:UPDATE_SNAPSHOTS="1"; go test ./internal/tui -run TestViewSnapshots -count=1; Remove-Item Env:UPDATE_SNAPSHOTS
```

## CI（GitHub Actions）

- 工作流 [`.github/workflows/ci-notify.yml`](.github/workflows/ci-notify.yml)；云湖机器人通知脚本 [`.github/workflows/ci-notify.sh`](.github/workflows/ci-notify.sh)。
- 触发：push 到 `main` / `master`、`v*.*.*` tag、PR、手动 `workflow_dispatch`。每次 push（分支）构建成功/失败都会通过云湖机器人推送 **Snapshot** 通知（包含最近提交与构建产物链接）；tag 构建会创建 Release（12 个常规产物 + 3 个 Win7 兼容产物 + `SHA256SUMS`）并推送 **Release** 成功/失败通知；PR 只跑检查与构建、不发通知。
- Release 需要仓库 Secrets：`YHCHAT_BOT_TOKEN`、`YHCHAT_RECV_ID`、`YHCHAT_RECV_TYPE`（`user` 或 `group`）；未配置时通知步骤跳过，不影响发布。
- `run:` 步骤统一 `shell: bash`：GitHub 默认 shell 是 `bash -e`（不带 `pipefail`），`cmd | tee log` 会把失败退出码吞成 0。新增带管道的步骤不要依赖默认 shell。
- Win7 兼容产物由 [go-legacy-win7](https://github.com/thongtech/go-legacy-win7) 构建，工具链版本与 SHA-256 固定在工作流里；升级 Go 时同步改这两处，不要去掉 `GOTOOLCHAIN=local` 与校验。
- 本机默认 PATH 里没有 gcc；如果装了 MSYS2，可以临时用 `CGO_ENABLED=1 CC=C:\msys64\mingw64\bin\gcc.exe`（并把该目录加进 `PATH`）在 Windows 上跑 `go test -race ./...`，效果与 CI 的竞态检查接近。


## 目录结构

```
main.go                      入口：flag 解析 + tea 程序启动
internal/api/                HTTP 客户端：登录、会话/消息、通讯录、社区、个人资料、群资料/成员、媒体上传（protobuf + JSON）
                              + 手写 RFC6455 WebSocket 客户端（ws.go/ws_proto.go：实时消息、心跳、重连、草稿）
internal/config/             token / 设备 ID / 多账号持久化（`~/.neoyunhu/config.json`）
internal/logging/            日志（`~/.neoyunhu/log/`，按天分文件 + 单文件超过 5MB 再切分备份，保留最近 7 天；轮转参数为代码常量，无环境变量；主目录不可写时依次回退系统临时目录、当前目录）
internal/cache/              媒体缓存（`~/.neoyunhu/cache/`；下载串行化、启动时按 512 MiB 淘汰、拒绝本机/内网 URL）
internal/tui/                所有界面：app 根模型、登录页、聊天（mainwindow + chat_overlays）、通讯录、
                             社区、我的（home）、共享侧边栏（shell）、样式、快照测试
internal/captchaimg/         图形验证码 → ANSI 半块字符渲染（含真实图片 fixture）
tools/build/                 跨平台全量构建器（被 scripts/build.* 调用）
.github/workflows/ci-notify.yml  GitHub Actions：CI + Release + 云湖机器人通知
.github/workflows/ci-notify.sh   云湖通知脚本（由工作流以 bash 调用）
docs/API_NOTES.md            实际调用的 API 实测记录（协议字段、实测响应）
docs/VERIFICATION.md         独立验收报告（登录里程碑）
vendor/                      依赖（提交进仓库，离线构建）
```

## 代码约定

- 代码风格：`gofmt` 必须干净；`go vet` 必须通过。注释中英文均可，用户可见文案使用中文。
- 项目对外名称为 **Neoyunhu**；代码中的模块路径、二进制名、配置目录、日志名等统一使用全小写 `neoyunhu`（或短名 `nyh`），不要使用 `NeoYunhu` / `NeoYunHu` 等驼峰模块名。旧名 `yhchat-tui`、`neoyhchat` 只允许出现在旧配置/环境变量迁移兼容代码和上游 API 文档引用中。
- **不要随意新增第三方依赖**。确需新增时：`go get` 后执行 `go mod tidy && go mod vendor`，并提交
  `go.mod`、`go.sum`、`vendor/`。
- UI 统一使用全终端布局：`internal/tui/layout.go` 的 `screenChrome*`（顶部标题栏 + 分隔线 + 内容 + 底部快捷键提示栏）。
  所有行宽高必须铺满终端；新增界面需在 `TestViewFitsTerminal` 的尺寸集合下通过。
- 样式集中在 `internal/tui/styles.go`，不要在 View 里重复内联颜色。
- 单行文本进入终端前必须考虑宽度一致性：emoji 修饰序列（肤色/ZWJ/变体选择符）、Unicode 行分隔符、Tab 会导致终端实际宽度大于 lipgloss 计算宽度，使全屏帧多出一行并打乱渲染；统一用 sanitizeDisplayText / padLine / truncate 归一化。
- **Bubble Tea textinput 的 placeholder 必须是 ASCII**：CJK placeholder 会触发 upstream 渲染 NUL 字节的 bug。
- Windows 控制台输入的非 BMP 字符（如 emoji）会以两条 UTF-16 代理对 KeyMsg 到达，由 App.normalizeKey 合并后再路由；新增输入入口必须走 App.Update 的 KeyMsg 归一化，不能直接处理原始按键。
- 页面统一通过 `internal/tui/shell.go` 的 `renderSidebar` 渲染侧边栏，通过 `switchSectionMsg` 切换页面；新增页面需同时更新 App 的 screen/路由/View 与 `TestViewFitsTerminal`。
- 实时消息统一由 `internal/api.WSClient` 产生 `WSEvent`，App 通过 `wsEventMsg{ws: client, ...}` 转发给聊天模型；`wsEventMsg` 必须携带来源 client，App 只处理当前连接的事件/关闭信号。测试中必须设置 `app.wsEnabled=false`，禁止建立真实 WebSocket 连接（WS 层测试使用本地假 TCP 服务器）。
- `vendor/github.com/charmbracelet/bubbletea/key_windows.go` 有本地补丁：Windows Console Host 的 window-buffer-size 事件报告的是含 scrollback 的缓冲区尺寸，补丁改为查询可见窗口尺寸。`go mod vendor` 会覆盖此补丁；升级 Bubble Tea 时需确认上游已修复或重新应用。
- Windows 实际运行会在底部预留 1 行（`tui.SetTerminalHeightInset(1)`）：Console Host 在帧正好填满窗口时会向上滚动一行，导致标题栏/提示栏错位。测试不设置该 inset，快照保持全高。
- Windows Console Host（CJK 字体）会把 East Asian Width 为 `A` 的字符（`…`、`·`、`●`、`→`、弯引号、西里尔字母等）渲染成 2 格，而 lipgloss 按 1 格计算；box drawing / block 字符（`─`、`│`、`▌`、`█`）在该字体下仍是 1 格。整行因此会多出若干格、在终端里折行并滚动 alt screen，让标题栏丢失、后续重绘错位。启动时 `tui.DetectConsoleWidthMode` 会探测并调用 `tui.SetConsoleWidthMode`；**布局里所有宽度计算必须用 `displayWidth` / `displayWidthRune` / `padLine` / `truncate` / `truncateDisplay`，不要直接调用 `lipgloss.Width`**（`displaytext.go` 里判断零宽字符的地方除外）。`eastasianwidth.go` 是 Unicode East_Asian_Width 数据表，升级 Unicode 数据时需重新生成。
- 时间格式必须使用 `timeNow` / `timeLocation`（`internal/tui/mainwindow.go`），测试会冻结时间保证快照确定性。
- 鼠标：`main.go` 通过 `tea.WithMouseCellMotion()` 开启；各页面与聊天 overlay 在 Update 中处理 `tea.MouseMsg`，用 `shell.go` 的 `mouseBodyLocal` / `standardColumns` / `isLeftClick` / `wheelDelta` 做命中测试；overlay 支持右键关闭。新增可点击区域要同步加 `mouse_test.go` 用例。
- 新增/修改 API 调用时：同步更新 `docs/API_NOTES.md`，并在 `internal/api/*_test.go` 加 protobuf fixture 测试。
- 不要修改 `internal/api/proto.go` 中已验证的 UserInfo 解码语义（字段号/类型以 `../yhchatAPI/src/full.proto` 为准）。

## 测试约定

- 全部离线：使用 `internal/tui/helpers_test.go` 的 httptest mock server 与 `internal/api` 中的本地假 WebSocket 服务器；**禁止在测试中访问真实服务**。修改 `internal/cache` 时同步补下载串行化、URL 校验与容量清理测试。`internal/cache` 的后台清理（`PruneAsync`）必须在测试结束前等待完成（`useTempCache` 的 cleanup 已调用 `waitForAsyncPruneForTest()`）：它读取缓存目录，不能和测试恢复目录 override 并发，否则 `-race` 会报数据竞争。
- 真实账号 token / 密码 / 短信码绝对不能出现在测试、日志、提交里；测试使用假 token（如 `test-token-1`）。
- 界面变更必须同步 `internal/tui/testdata/snapshots/*.txt`（纯文本快照，`TestViewSnapshots` 逐字节比较；快照文件缺失会直接失败，需用 `UPDATE_SNAPSHOTS=1` 显式重建）。
- 提交前必须全绿：`gofmt -l main.go internal tools` 为空、`go vet ./...`、`go test ./... -count=1`。

## 安全

- 不提交 token/密码/个人配置；`dist/`、`.gopath/`、`.gocache/`、`.gomodcache/`、`_tools/` 已在 `.gitignore`。
- 运行时 token 只保存在 `~/.neoyunhu/config.json`（Unix 下 0600；Windows 上权限位不生效，默认位置依赖 `%USERPROFILE%` 的目录 ACL，自定义 `-config` 路径需自行保护），不打印到 UI/日志。**不保存手机号，也不在界面回填/显示手机号**（含掩码形式）；手机号只在当前登录请求中使用。
- emoji 输入/发送已支持；显示效果取决于终端字体（缺少字形时可能显示为方块）。
- 测试/文档只允许使用保留示例号 `13800000000`、`13800001234`（掩码形式 `138****1234`）；禁止从 `~/.neoyunhu/config.json` 或真实账号界面复制手机号、邮箱、token 到任何文件、快照或提交信息（`internal/privacycheck` 测试会扫描仓库）。
- 日志不得写入 token、消息正文或文件内容（当前只记录 HTTP 方法/路径/状态/耗时与 WS 生命周期/命令名）；媒体缓存只保存公开 CDN 内容。
- 不要把用户的真实 token 硬编码进源码或测试。

## Git 约定

- 本仓库的提交身份通过仓库本地配置指定：`DeepSeek Harness Agent <agent@localhost>`（AI 代理身份）；
  用户手动提交的 commit 保留其本人身份，不要改写。
- 每个可工作的里程碑提交一次，提交信息使用英文 Conventional Commits：`feat:` / `fix:` / `docs:` / `test:` / `build:` / `chore:`。
- 提交前确认 `git status` 中只包含本次改动的文件；不要提交构建产物、临时探针、截图中间文件。
- 不强制 GPG 签名；在本仓库可用 `git -c commit.gpgsign=false commit --no-gpg-sign`。

## 参考

- 上游 API 文档：`../yhchatAPI/src/api/v1/*.md`、`../yhchatAPI/src/full.proto`、`../yhchatAPI/src/api/wss/`
- 本项目 API 实测记录：[`docs/API_NOTES.md`](docs/API_NOTES.md)
- 登录里程碑独立验收报告：[`docs/VERIFICATION.md`](docs/VERIFICATION.md)























