[English](README.md) | [中文](#prochub)

# ProcHub

<p align="center">
  <img src="assets/readme/hero.zh-CN.svg" width="100%" alt="ProcHub：让本地服务一直运行，不用盯着终端标签页">
</p>

ProcHub 是一个桌面端的进程管理工具，用来照看开发时长期跑着的服务。命令只填一次，它会在需要时或应用启动时把进程拉起来，进程退出后按策略重启，停止时先发信号再强制结束，stdout 和 stderr 分开写进滚动日志，界面里能实时看。后端 Go，界面 Vue 3，每个平台一个可执行文件。

## 下载

各平台的安装包都在 [Releases](https://github.com/modstart-lib/prochub/releases)：

| 平台 | 安装包 |
| --- | --- |
| Windows | `.exe`（amd64、arm64）|
| macOS | `.dmg` 或 `.zip`（Intel、Apple Silicon）|
| Linux | `.AppImage` 或 `.deb`（amd64、arm64）|

进程配置、设置和日志都放在应用数据目录，设置页会显示实际路径并支持一键打开。main 分支的构建以 `snapshot-*` 预发布形式发布，想要稳定版请挑 `v*` 的 tag。每个版本都附带 `checksums.txt`。

## 截图

<p align="center">
  <img src="demo/image/home.png" width="100%" alt="进程列表按运行中、已停止、失败分组，显示 PID 与重启次数">
</p>

| 新增进程 | 高级设置 | 环境变量 |
|:---:|:---:|:---:|
| <img src="demo/image/process-add.png" width="100%" alt="新增进程弹窗"> | <img src="demo/image/process-add-advanced.png" width="100%" alt="开机自启、重启策略与最大重试次数"> | <img src="demo/image/process-add-env.png" width="100%" alt="自定义环境变量与 .env 文本导入"> |

| 编辑与详情 | 进程日志 | 设置 |
|:---:|:---:|:---:|
| <img src="demo/image/process-edit.png" width="100%" alt="编辑进程弹窗"> | <img src="demo/image/process-logs.png" width="100%" alt="日志窗口，支持搜索、过滤与持续跟随"> | <img src="demo/image/setting.png" width="100%" alt="主题、语言、开机自启、版本更新与数据目录"> |

## 能做什么

| 功能 | 具体行为 |
| --- | --- |
| 重启策略 | `always`、`on_failure`、`never` 三种，可设最大重试次数和两次尝试之间的冷却。|
| 启动与停止 | 每个进程单独启停。停止先发 SIGTERM，超时后强制结束。关掉窗口后进程继续在托盘里跑，再次启动会唤回原来的窗口。|
| 开机自启 | 进程可以设置成随应用启动；应用自身的开机自启用 LaunchAgent（macOS）、XDG autostart（Linux）或注册表（Windows）。|
| 日志 | stdout 与 stderr 分开采集，滚动文件的行数与保留份数可调；日志窗口读取磁盘上保留的历史，支持搜索、过滤、向前翻页和持续跟随，并可导出完整日志。|
| 导入导出 | 进程配置导出为 JSON。导入前先预览文件，同名进程可选择跳过或覆盖；覆盖只改配置，不会中断正在运行的进程。|
| WSL | Windows 下可以在设置页启动、停止、重启 WSL，并单独设置开机时是否自动启动 WSL。|
| 版本更新 | 应用内更新：从最快的镜像下载，校验 sha256，断点续传，装好后重启进入新版本。|

## 工作原理

每个进程都在应用内的一条守护循环里。循环负责拉起命令、等它退出，再把退出码交给重启策略。

<p align="center">
  <img src="assets/readme/lifecycle.zh-CN.svg" width="100%" alt="命令被拉起成为子进程，退出后由重启策略决定是否再次启动">
</p>

每个条目只有一条运行循环，所以崩溃重启和手动启动不会同时拉起两个子进程；在重试冷却期间点停止，也不会被重新拉起。

窗口和命令行是同一套运行时的两个前端。应用启动时在本地开一个控制端口，把端口和令牌写进 `auth.json`；`prochub` 子命令读到这个文件后，直接和已经开着的应用通信。

<p align="center">
  <img src="assets/readme/control.zh-CN.svg" width="100%" alt="ProcHub 窗口与 prochub 命令行都连到同一个本地控制接口，由它持有进程守护与日志">
</p>

## 命令行

命令行和主程序是同一个可执行文件：不带已知子命令时照常打开界面，带子命令时通过控制接口与运行中的应用通信。

```bash
# macOS：把已安装的应用链接成 `prochub` 命令（需要 /Applications 下已有应用）
make cli

prochub process list                       # 列出全部进程
prochub process start <id>                 # 启动进程
prochub process stop <id>                  # 停止进程
prochub process logs <id> --tail 200       # 查看最后 200 行日志
prochub process logs <id> --follow         # 持续输出新增日志
prochub config get                         # 查看当前配置
prochub config set theme light|dark        # 设置明暗主题
prochub config set language zh|en          # 设置界面语言
prochub config set autostart on|off        # 设置开机自动启动
prochub config set autostart-wsl on|off    # 设置开机时自动启动 WSL
prochub wsl status                         # 查看 WSL 运行状态
prochub wsl start                          # 启动 WSL
prochub wsl stop                           # 停止 WSL
prochub wsl restart                        # 重启 WSL
prochub update check                       # 检查最新版本
prochub update download                    # 检查、下载并校验
prochub status                             # 查看运行状态
prochub version                            # 查看版本
```

命令能生效的前提是应用正在运行，进程归它管。日志文件在数据目录下（`<dataDir>/<logDir>/<id>`），所以界面开着时 `logs` 也能读。

`autostart-wsl` 只决定“开机时是否顺带启动 WSL”，与应用自身的开机自启互相独立，也不影响手动 `wsl start` / `wsl stop`。

## 从源码构建

环境要求：Go 1.24+、Node.js 18+、[Wails CLI](https://wails.io/docs/gettingstarted/installation)。

```bash
# 前端依赖
cd frontend && npm install && cd ..

# Go 依赖
go mod download

# 开发模式，支持热重载
wails dev

# 生产构建，产物在 build/bin
wails build
```

## 交流沟通

> 添加好友时备注“ProcHub”

| 微信交流群 | QQ 交流群 |
|:---:|:---:|
| <img src="https://open.tecmz.com/code_dynamic/wx" width="200" alt="微信交流群二维码"> | <img src="https://open.tecmz.com/code_dynamic/qq" width="200" alt="QQ 交流群二维码"> |

## 许可证

[Apache 2.0](LICENSE)
