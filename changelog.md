# Changelog

## [unreleased]

- 新增：左侧导航底部新增「反馈」入口，在进程页和设置页都能直接打开工单反馈
- 修复：macOS 顶部菜单栏的托盘图标会随系统深浅色自动切换，Linux 也会按桌面面板明暗显示清晰的托盘图标

## v0.9.0 断电不再丢进程列表，配置能换设备还原

- 新增：进程列表能导出成 JSON 文件，里面只有配置，不含运行状态
- 新增：导出的配置能在另一台设备导入还原
- 新增：导入前会先预览文件内容和同名进程
- 新增：同名进程可选跳过或覆盖，覆盖只改配置、不中断运行
- 新增：应用重启后，日志窗口还能看到之前的历史日志
- 新增：日志窗口能向前翻看更早的记录
- 新增：日志可以整份导出
- 修复：删除中间进程后再新增，新进程只领空闲编号，重号的旧配置下次启动自动改号
- 修复：点停止后不响应的进程会真正结束，不再留在后台继续运行
- 修复：停止期间显示「停止中」，状态等进程结束后才更新
- 修复：一个进程刷日志时新增、导入或删除另一个进程，不再有小概率让应用直接退出
- 修复：断电或异常退出后，进程列表还是原来的样子，不会再变成空列表
- 修复：配置万一损坏会保留一份副本并写进系统日志，不再按空列表启动
- 修复：改进程时切换主题或语言，不会冲掉刚改的进程配置
- 修复：主题和语言同时修改，两个都会保留
- 修复：配置存盘失败时，界面和磁盘不会再显示不一致的内容
- 优化：工单反馈会附上每个进程最近 200 行日志，也能关掉不带日志

## v0.8.0 应用内直接更新，下载断了可续传

- 新增：设置页检查更新后，自动从最快的镜像下载当前平台的安装包，校验 `sha256` 通过再替换并重启。更新服务不可用时回落到 GitHub Releases 直连
- 新增：下载中断会保留已下好的部分，下次从断点继续，多个镜像之间也能接力；失败自动重试，最多 4 轮，校验不过就丢掉重下
- 新增：默认跟随最新的 Release，beta 打包完就能收到，也能切到只看正式版或只看测试版；客户端会自己比较版本号，不会把用户降成旧版
- 新增：设置页版本区显示新版本号、更新说明和下载进度，下载完直接点「立即重启并更新」；只有 dmg、deb 这类不能自动替换的包时，改为打开下载页
- 新增：更新前必须先停掉所有托管进程，还有进程在跑会明确提示；更新完成后只拉起设了开机自启的进程
- 新增：CLI 新增 `prochub update check|download`，可以直接跑通从检查到下载校验的整条链路
- 新增：进程列表工具栏新增「按状态分组」开关，默认开启，选择会记住。关掉后卡片回到单一网格并按 ID 固定位置，启停一个进程不会把其他卡片挤到下一行
- 新增：进程命令超长时，卡片上显示「头…尾」，鼠标悬停可以看完整命令，不再换行撑高卡片
- 优化：发版流程统一，main 分支快照和 tag 发布都会产出并公证 macOS zip、上传 `checksums.txt`，带后缀的 tag 自动标为 pre-release
- 优化：Linux 上替换 AppImage 后会拉起新版本；下载镜像地址改由更新服务按客户端下发，客户端不再内置代理地址
- 优化：切换分组或启停进程时卡片移动有了过渡动画，新位置的卡片淡入，布局不再硬跳
- 优化：托盘和退出过程的每一步都写进系统日志：托盘何时就绪、点了什么、退出卡在哪、当时的进程状态。日志改为单独线程按顺序写，不会拖慢托盘动作
- 优化：进程每次启动、退出、重启、停止都记录 PID、命令和触发原因，异常子进程能查到从哪来
- 修复：托盘菜单「退出」长时间运行后点了没反应。日志写入、进程状态查询和结束进程都加了超时与兜底，任意一环卡住都不会再拖住退出；Windows 下退出改为直接向主窗口投递 `WM_QUIT`
- 修复：托盘菜单一次退出失败（比如还有进程在跑）之后，右键菜单会全部失效，只能重启应用。现在每次点击独立处理，菜单不会再静默失灵
- 修复：进程卡片底部按钮被挤到下一行、卡片高低不齐。运行信息和操作按钮分成两行，按钮统一右对齐，底部贴齐
- 修复：同一条目偶发被拉起两个子进程，失败重试冷却期间点「停止」还会被重新拉起。现在每个条目只有一个运行循环，停止会等它真正退出
- 修复：进程状态读取与启动流程之间的数据竞争，避免偶发异常

## v0.7.0 命令行工具与本地控制接口上线，进程管理全面升级

- 新增：`internal/config` 新增演示数据播种能力（`SeedEnabled` / `SeedDemoConfig` / `DemoProcesses`），仅在 `PROCHUB_SEED` 为真且进程列表为空时填充，保留语言/主题等既有偏好
- 新增：进程卡片新增「详情」按钮，打开只读「进程配置详情」弹窗（基础配置 / 运行状态 / 高级设置 / 环境变量），补齐运行中进程因编辑按钮被禁用而无法查看配置的缺口
- 新增：控制接口新增 `POST /control/show`（客户端 `Client.Show`），供二次启动的进程请求已运行实例恢复并聚焦主窗口
- 新增：进程新增/编辑弹窗的环境变量支持「文本导入」——粘贴标准 `.env` 文本（每行 `KEY=VALUE`，支持 `#` 注释、空行与引号包裹的值）一键导入，同名键覆盖已有值、新键追加
- 新增：运行时诊断——渲染进程错误（未捕获异常、Promise 拒绝、Vue 错误、脚本/资源加载失败）先写入本地系统日志再上报远端，并在启动与挂载阶段写入 `renderer.boot` / `renderer.mounted` 标记，便于区分「未加载」与「挂载崩溃」导致的白屏
- 新增：Go 暴露方法统一 panic 兜底（`recoverPanic`），panic 时把方法名与堆栈写入系统日志并继续向上抛出错误，避免崩溃被静默吞掉
- 新增：设置页在生效数据目录非默认（`PROCHUB_DATA_ROOT` 或 `client.json` 的 `dataRoot` 覆盖）时，显示实际运行路径并支持一键打开定位到该目录
- 新增：新增 `DESIGN.md` 设计规范，统一颜色令牌、圆角、间距、字体、组件与深色模式约定
- 新增：命令行工具（与主程序同一可执行文件，无参启动界面，带子命令时执行 CLI）：`process list/start/stop/logs`（日志支持 `--tail`/`--follow`）、`config get/set theme|language|autostart|autostart-wsl`、`wsl status/start/stop/restart`、`status`、`version`，通过启动时写入数据目录的 `auth.json`（端口 + 令牌）与运行中的应用通信
- 新增：应用启动时在 `127.0.0.1:53093` 启动本地控制接口（携带令牌鉴权），退出时自动清理 `auth.json`
- 新增：主题改为后端配置存储（`AppConfig.theme`），新增 `SetTheme`/`SetLocale` 接口并统一配置写入路径；CLI 或外部变更主题/语言时通过事件实时同步到界面
- 新增：进程列表或状态变更时广播 `processes:changed` 事件，CLI 启停进程后界面自动刷新为最新状态
- 新增：CLI 新增独立 `wsl` 子命令：`prochub wsl status|start|stop|restart`，用于查看 WSL 状态并手动启停；控制接口新增 `/control/wsl` 系列端点
- 新增：WSL 管理新增 `Stop` 能力（`wsl --shutdown`），补齐此前只有启动/重启的缺口
- 优化：新增进程详情弹窗 UI 测试，以及「运行中进程查看详情」业务逻辑测试
- 优化：进程列表改为响应式多列网格（窄屏 1 列 / 中屏 2 列 / 宽屏 3 列），并按状态分组（运行中 / 失败 / 已停止），新增带实时计数的状态筛选栏（全部 / 运行中 / 已停止 / 失败），解决进程数量达到 10 个以上时单列长滚动、难以定位的问题
- 优化：新增进程状态筛选与分组 UI 测试、以及「状态筛选 + 搜索」组合业务测试
- 优化：更新 demo 首页截图以反映进程列表多列网格与状态分组的新布局
- 优化：单实例相关路径补充系统日志（`single-instance` 组件）——前置守卫记录放行/退出原因（auth 陈旧、PID 已死、实例不可达），首实例记录收到显示请求，Wails 兜底锁记录拦截到的二次启动，便于后续定位「为何起了第二个实例」
- 优化：系统日志的目录与滚动配置收敛到 `logging.NewSystemLogger` / `logging.SystemLogDir`，供启动阶段（配置加载前）复用
- 优化：新增环境变量文本导入 UI 测试（解析去重、覆盖已有键、导入弹窗开关、编辑弹窗导入）
- 优化：Wails 框架内部日志（绑定调用错误、恢复的 panic、启动阶段日志）通过 `WailsLogger` 接入系统日志文件，与业务日志统一落盘
- 优化：设置页改为分组布局（外观 / 启动 / Windows 子系统（WSL）/ 通用）并新增 `SettingGroup` 分组标题组件，消除 WSL 项被缩进成「开机自动启动」子项的层级误导
- 优化：WSL 拆分出独立 `SettingWSL.vue`，启停按钮按状态动态显示（运行中只给「停止/重启」、已停止只给「启动/重启」），移除无意义的禁用按钮占位
- 优化：两个开机自启开关通过分组与图标区分——ProcHub 自启改用 Rocket 图标，「WSL 开机自启」归入 WSL 分组并简化文案
- 优化：深色模式改由 `ConfigProvider` 主题统一驱动，移除 `style.css` 中 30 余条 `.dark .ant-* !important` 双重覆盖，深色主色统一为 `#34d399`
- 优化：界面字体改为系统原生字体栈，移除 Google Fonts CDN 外链，避免离线或受限网络下加载失败
- 优化：设置页分区图标统一为 Emerald 配色（移除 indigo/green/purple/blue 混用），并修复主题切换按钮中永不生效的 indigo 覆盖
- 优化：设置页拆分复用 `SettingSection` 组件，统一图标底块、标题、间距与右对齐；「关于」改为与其他分区一致的行式布局，工单反馈弹窗改为响应式宽度并移除 iframe 负边距 hack
- 优化：进程卡片抽取为独立 `ProcessCard.vue`，进程页收敛为单一页面容器（统计区并入），页面标题字号统一
- 优化：新增/编辑进程弹窗抽取共用 `ProcessFormTabs.vue`，消除约 150 行重复模板与样式；弹窗宽度改为响应式 `min(600px, 90vw)` / `95vw`
- 优化：统一空状态组件 `AppEmptyState.vue`、统一使用 `<a-input-search />`，移除全部 `size="small"` 按钮与 `type="text"` 删除按钮，操作图标统一 `w-4 h-4` + `aria-hidden`
- 优化：日志弹窗头部与工具栏左右内边距统一，行数文案改为「共 N 行」
- 优化：`tests/run.ts` 首次构建等待超时放宽至 10 分钟，并忽略 `ResizeObserver loop` 无害告警
- 优化：更新 demo 截图以反映新视觉
- 优化：端口规范化为 53090 段（53090 自动化测试端口 / 53091 前端开发端口 / 53092 截图端口 / 53093 CLI 控制接口端口），避免与其他程序调试时端口冲突。
- 优化：统一 `applyConfig` 为唯一配置写入路径（持久化 + 开机自启副作用 + 托盘语言刷新 + 界面事件通知），消除各处分散保存逻辑
- 优化：新增 `internal/control`、`internal/cli`、`internal/logging` 的控制接口与命令行测试
- 优化：配置变更改由后端统一广播全量 `config:changed` 事件（携带完整配置与变更来源），前端 Store 集中承接，CLI/托盘等外部来源改动主题、语言、开机自启后界面即刻同步
- 优化：配置与进程写入全部收敛到 `applyConfig` 单一写入路径，消除 `AddProcess`、`RemoveProcess`、`UpdateProcess`、`SetProcessAutoStart`、设备 UUID 等处的旁路保存
- 优化：开机自启/WSL 自启状态由界面组件局部 ref 上移到 Store，移除脆弱的回调注册桥接
- 优化：解除 WSL 与「开机自启」的相互依赖——`AutoStartWSL` 不再需要应用开机自启为前置条件，`startWSLOnBoot` 移除对 `IsEnabled` 的检查
- 优化：设置页 WSL 拆为独立分区（运行状态 + 启动/停止/重启按钮 + 开机自启开关），仅在 Windows 显示，与应用开机自启状态完全解耦；移除 `wsl-inactive` 置灰与 `requiresAutoStart` 提示
- 修复：Windows 下偶发双击 exe 起第二份进程并卡死（无窗口、无托盘图标，只能到任务管理器结束）——Wails v2 的 Windows 单实例锁在 `CreateMutex` 返回非「已存在」错误（如以管理员/普通身份混用时权限不一致）或首实例隐藏窗口尚未就绪时会直接放行新实例，而新实例与首实例共用同一个 WebView2 用户数据目录，会在 WebView2 初始化中因 `ERROR_INVALID_STATE` 永久卡在自旋消息循环；现在 `main()` 在 `wails.Run` 之前增加进程级前置守卫：读取数据目录 `auth.json`、校验 PID 存活并向首实例 `POST /control/show` 让其显示窗口后直接 `os.Exit(0)`，从根本上不让第二个实例走到 WebView2，Wails 单实例锁保留为兜底
- 修复：Windows 托盘图标运行一段时间后失去响应（无法双击唤起窗口、无法右键菜单、无法退出）——托盘消息循环由 `go trayManager.Run()` 在新 goroutine 中运行，而 `fyne.io/systray` 用 `GetMessageW` 在调用线程上抽取消息、Windows 又把窗口消息投递到创建窗口的线程，goroutine 被调度器迁移到其它 OS 线程后即抽错队列、消息再也无法分发；现于 `Run()` 的 Windows 分支调用 `runtime.LockOSThread()` 把消息循环固定在拥有窗口的线程上，并把托盘左键回调改到独立 goroutine 执行，避免 `ShowWindow`/`SetForegroundWindow` 等跨线程调用阻塞消息循环
- 修复：Windows 下守护启动的控制台子进程日志中文乱码——子进程输出被重定向到管道时按系统 ANSI 代码页（简体中文为 CP936/GBK）而非 UTF-8 编码，现统一解码为 UTF-8 后再落盘与推送（`internal/platform` 新增 `DecodeOutput`，按代码页转码 UTF-8 直通）；同时修复系统信息中 `osVersion` 同类乱码（如「版本」显示为「�汾」）
- 修复：设置页「关于」GitHub 按钮图标由 `Globe`（易误解为官网）改为 `Github`
- 修复：修复重启策略、工单反馈、错误标签、进程计数等硬编码文案未走 i18n 的问题
- 修复：清理未使用的 Nunito 字体文件、tailwind `display/body` 字体族与 `brand-*` 颜色等死配置；`AppLogo` 补齐圆角底避免深色模式下对比度不足
- 修复：`index.html` 增加首屏主题脚本，避免深色模式启动闪白
- 修复：CLI 并发修改不同配置项时相互覆盖（读改写丢失更新），配置与进程写入增加互斥锁保护，并通过 `-race` 全量校验

## v0.6.0 Windows 托盘交互优化，WSL 自动启动，数据目录配置增强

- 新增：Windows 下单击托盘图标直接显示主界面，右键才弹出托盘菜单
- 新增：托盘退出时若仍有进程在运行则阻止退出，自动显示窗口并在界面弹出提示（列出运行中的进程名），需先手动停止全部进程后才能退出；`QuitApp` 采用相同策略
- 新增：Windows 下设置页「开机自动启动」下方新增「自动启动 WSL」子选项，仅当开启开机自动启动时生效；开启后会显示 WSL 运行状态（运行中/已停止/未安装）并支持「开启」「重启」操作，应用随开机启动时自动拉起 WSL
- 新增：新增 `make update-version VERSION=x.y.z` 命令（`scripts/update-version.sh`），一键同步更新 `app.go`、根/前端 `package.json`、两个 `package-lock.json`、`tests/screenshot.ts` 中的版本号，支持 `x.y.z` 及 `x.y.z-beta` 格式并校验非法输入
- 新增：数据目录支持 `PROCHUB_DATA_ROOT` 环境变量覆盖（优先级最高，支持 `~/` 展开），并新增 `~/.prochub/client.json` 的 `dataRoot` 字段（默认 `~/.prochub/data`）作为第二优先级；正式安装版可通过 macOS Info.plist 的 `LSEnvironment` 注入，实现正式使用数据与开发测试完全隔离
- 新增：新增跨平台数据目录解析模块（`internal/platform/appdir`），统一将配置与日志存储至 `~/.prochub` 并自动创建目录
- 优化：数据目录解析逻辑收敛至平台模块，兼容 macOS/Linux/Windows（含 HOME 环境变量缺失时的兜底处理）
- 修复：Windows 下被隐藏的窗口无法恢复显示：Wails 的 `WindowShow`/`WindowUnminimise` 仅调用 `SW_SHOW`，对 `SW_HIDE` 隐藏的窗口无效，新增 `_windows` 平台实现按窗口类名与标题定位 HWND 并调用 `SW_RESTORE`；同时统一为 `platform.ShowMainWindow`（应用于托盘显示、二次启动、退出受阻等场景）
- 修复：Windows 下托盘「退出」被运行中进程阻止时，若界面此前已隐藏则先恢复并显示界面，再弹出提示，避免提示弹窗用户看不到
- 修复：托盘菜单「退出」无法真正退出应用（图标消失但进程残留）：新增 quitting 标志区分「关闭窗口=隐藏」与「真正退出」，退出时 `OnBeforeClose` 不再拦截关闭，应用可正常退出
- 修复：Windows 下调用 `wsl.exe` 不再弹出黑色控制台窗口（`CREATE_NO_WINDOW`）；启动 WSL 改为用登录 shell（`/bin/bash -l -i`）拉起并持有常驻，确保 `/etc/profile`、`~/.profile`、`~/.bashrc` 生效（环境与命令行 `wsl` 一致），并新增「启动中」状态以覆盖 WSL 冷启动耗时较长的情况
- 修复：`make dev-seed-test` 进程清理由 `pkill -f ProcHub` 改为精确匹配 `build/bin/ProcHub`，避免误杀已安装的正式版 ProcHub.app；测试启动前强制清除 `PROCHUB_DATA_ROOT`，确保种子数据只写入默认目录
- 修复：`ProcessEditModal.vue` 使用 `FileSearch` 图标但未导入（测试拦截 Vue warn 时发现）

## v0.5.0 App Store 构建支持，组件重构更易维护

- 新增：新增 `isAppStoreBuild` 标识，通过 `VITE_APPSTORE_BUILD` 环境变量检测是否为 App Store 发布构建
- 新增：在 App Store 构建中隐藏版本检测按钮并禁用启动时自动版本检测
- 优化：将 `Setting.vue` 拆分为独立子组件：`SettingTheme`、`SettingLanguage`、`SettingAutoStart`、`SettingVersion`、`SettingAbout`，提升代码可维护性
- 优化：重构进程模态框组件：将 `AddModal`、`EditModal`、`LogsModal` 重命名为 `ProcessAddModal`、`ProcessEditModal`、`ProcessLogsModal`，并新增 `ProcessDashboardSummary` 组件
- 优化：从 macOS entitlements 中移除 `com.apple.security.network.server` 权限
- 优化：通过在 `<body>` 元素上设置 `spellcheck="false"` 禁用浏览器拼写检查
- 优化：App Store CI 工作流在 Wails 构建步骤中自动注入 `VITE_APPSTORE_BUILD=true` 环境变量
- 修复：修复 Windows 托盘图标不显示：Windows 下改用 `systray.Run`，使托盘窗口与其消息循环在同一系统线程运行
- 修复：修复进程卡片上无法点击的开机自启开关：移除硬编码的 `disabled`，新增 `SetProcessAutoStart` 后端接口，切换开关不会停止正在运行的进程
- 修复：修复在移动和重命名视图文件后导入路径和组件引用错误

## v0.4.0

- v0.4.0 发布

## v0.3.0

- v0.3.0 发布

## v0.2.0

- v0.2.0 发布

## v0.1.0

- v0.1.0 发布
