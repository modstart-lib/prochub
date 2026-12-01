[English](#prochub) | [中文](README.zh-CN.md)

# ProcHub

<p align="center">
  <img src="assets/readme/hero.svg" width="100%" alt="ProcHub — keep local services running without babysitting terminal tabs">
</p>

ProcHub is a desktop app for the background services you run while developing.
Point it at a command once: it starts that command on demand or at launch,
restarts it by policy when it dies, stops it cleanly, and keeps stdout and stderr
in rolling log files you can follow live. Go backend, Vue 3 window, one binary
per platform.

## Download

Installers for each platform are on the [releases page](https://github.com/modstart-lib/prochub/releases):

| Platform | Package |
| --- | --- |
| Windows | `.exe` for amd64 and arm64 |
| macOS | `.dmg` or `.zip` for Intel and Apple Silicon |
| Linux | `.AppImage` or `.deb` for amd64 and arm64 |

Process definitions, settings and logs live in the app data directory; the
settings page shows the exact path and opens it. Builds from `main` are published
as `snapshot-*` pre-releases, so pick a `v*` tag when you want a stable version.
Every release ships a `checksums.txt`.

## Screenshots

<p align="center">
  <img src="demo/image/home.png" width="100%" alt="Process list grouped by running, stopped and failed, with per-process PID and restart count">
</p>

| Add a process | Advanced settings | Environment variables |
|:---:|:---:|:---:|
| <img src="demo/image/process-add.png" width="100%" alt="Add process dialog"> | <img src="demo/image/process-add-advanced.png" width="100%" alt="Autostart, restart policy and max retries"> | <img src="demo/image/process-add-env.png" width="100%" alt="Custom environment variables and .env text import"> |

| Edit or inspect | Logs | Settings |
|:---:|:---:|:---:|
| <img src="demo/image/process-edit.png" width="100%" alt="Edit process dialog"> | <img src="demo/image/process-logs.png" width="100%" alt="Log window with search, filter and follow"> | <img src="demo/image/setting.png" width="100%" alt="Theme, language, autostart, updates and data directory"> |

## What it does

| Feature | Behavior |
| --- | --- |
| Restart policy | `always`, `on_failure` or `never`, with a retry limit and a cooldown between attempts. |
| Start and stop | Start and stop each process on its own. Stop is graceful: SIGTERM, then a kill after the timeout. Closing the window leaves everything running in the tray, and launching again focuses the open window. |
| Autostart | Per process at app launch, and the app itself on boot through a LaunchAgent (macOS), XDG autostart (Linux) or the registry (Windows). |
| Logs | stdout and stderr captured separately into rolling files with configurable line and file limits. The log window loads the retained history, searches, filters, pages back through older lines and follows new ones; the full retained log can be exported. |
| Import and export | Process definitions as JSON. Import previews the file and asks whether same-name entries are skipped or overwritten; overwriting changes stored config only and leaves a running process alone. |
| WSL | On Windows, start, stop or restart the WSL runtime from the settings page, and start it at boot independently of the app's own autostart. |
| Updates | In-app update that downloads from the fastest mirror, verifies sha256, resumes an interrupted download and restarts into the new version. |

## How it works

Each process you add runs under a supervisor loop inside the app. The loop starts
the command, waits for it to exit, and hands the exit code to the restart policy.

<p align="center">
  <img src="assets/readme/lifecycle.svg" width="100%" alt="A command starts, runs as a child process, exits with a code, and the restart policy decides whether it starts again">
</p>

Each entry has a single run loop, so a crash-restart and a manual start cannot
produce two children, and a stop during the retry cooldown cancels the restart.

The window and the CLI are two front ends on the same runtime. At startup ProcHub
listens on a local endpoint and writes its port and token to `auth.json`; the
`prochub` subcommands read that file and talk to the app you already have open.

<p align="center">
  <img src="assets/readme/control.svg" width="100%" alt="The ProcHub window and the prochub CLI both talk to one local control endpoint that owns the supervisor and logs">
</p>

## Command line

The CLI lives in the same executable. Running the binary without a known
subcommand opens the window as usual; with one, it talks to the running app
through the control endpoint.

```bash
# macOS: symlink the installed app as `prochub` (needs an app in /Applications)
make cli

prochub process list                       # list all processes
prochub process start <id>                 # start a process
prochub process stop <id>                  # stop a process
prochub process logs <id> --tail 200       # show the last 200 log lines
prochub process logs <id> --follow         # stream new log lines
prochub config get                         # show settings
prochub config set theme light|dark        # set the light/dark theme
prochub config set language zh|en          # set the UI language
prochub config set autostart on|off        # toggle auto-start on boot
prochub config set autostart-wsl on|off    # toggle auto-starting WSL on boot
prochub wsl status                         # show WSL runtime status
prochub wsl start                          # start WSL
prochub wsl stop                           # stop WSL
prochub wsl restart                        # restart WSL
prochub update check                       # check for a new version
prochub update download                    # check, download and verify
prochub status                             # show app status
prochub version                            # show the version
```

A command needs the app to be running, since that is where the processes live.
Log files sit under the data directory (`<dataDir>/<logDir>/<id>`), so `logs`
also reads them while the window is open.

`autostart-wsl` only controls whether WSL starts with the system at boot. It is
independent of the app's own autostart setting and does not affect the manual
`wsl start` / `wsl stop` commands.

## Build from source

Requirements: Go 1.24+, Node.js 18+, and the
[Wails CLI](https://wails.io/docs/gettingstarted/installation).

```bash
# frontend dependencies
cd frontend && npm install && cd ..

# Go dependencies
go mod download

# development mode, hot reload
wails dev

# production build, output in build/bin
wails build
```

## Community

> For the WeChat group, add the contact with the note "ProcHub".

| WeChat group | QQ group |
|:---:|:---:|
| <img src="https://open.tecmz.com/code_dynamic/wx" width="200" alt="WeChat group QR code"> | <img src="https://open.tecmz.com/code_dynamic/qq" width="200" alt="QQ group QR code"> |

## License

[Apache 2.0](LICENSE)
