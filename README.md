<p align="center">
  <img src="resources/icon.png" width="128" alt="Rapoo Mouse Driver icon">
</p>

<h1 align="center">Rapoo Mouse Driver</h1>

<p align="center">
  为 Apple 芯片 Mac 重写的雷柏 VT2 MAX 原生驱动<br>
  A native Apple silicon driver for the Rapoo VT2 MAX mouse
</p>

---

雷柏官方的 macOS 驱动 A HUB 是 x86 应用，基于 Web 技术栈，要靠 Rosetta 运行，而 macOS 即将不再支持 x86 应用。本项目用 Go 和 [MyGo](https://mygo.run/) 从零重写了一个原生 arm64 驱动，实现 A HUB 的全部功能，并加入了网页版 [hub.rapoo.com](https://hub.rapoo.com/) 上的新功能。

> [!IMPORTANT]
> 本项目是个人维护的非官方驱动，与雷柏（Rapoo）没有任何关联，也未获其认可。“Rapoo”“VT2 MAX”“A HUB”是其各自所有者的商标。

## 功能

- **设备概览**：连接方式、电量与充电状态、当前配置、DPI、回报率、传感器模式、无线信号和固件版本。
- **DPI 与性能**：在同一页中设置回报率（125–8000 Hz）、性能模式（办公到狂暴竞技）、按键扫描率（1K–8K）、无线射频策略、通讯协议和 DPI 档位。每个回报率各自保存一个性能模式。
- **按键设置**：为每个按键指定鼠标按键、键盘按键或组合键、多媒体键、DPI 功能或宏，也可以禁用按键。
- **宏管理**：录制、编辑宏并保存到鼠标。
- **参数设置**：传感器、按键与电源的细节参数。
- **配置管理**：切换和重命名鼠标保存的 8 套配置；把当前配置（DPI、按键、宏、性能参数）导出为 JSON 文件，或从文件导入。
- **无线配对**：让鼠标与 2.4G 接收器重新配对。
- **系统与应用**：macOS 指针的跟踪速度和滚动速度、登录时启动、低电量通知，以及浅色、深色或跟随系统的外观。
- **菜单栏图标**：滚轮的颜色显示电量，绿色转黄色再转红色，充电时为蓝色。关闭窗口后应用只留在菜单栏，不占用程序坞。

界面使用 macOS 26 的 Liquid Glass 风格。背景的点阵云团随性能设置变化：回报率越高，云团动得越快；扫描率越高，云团内的点阵闪烁越快；颜色随性能模式改变。

## 支持的设备

| 设备 | 连接方式 | USB ID |
|---|---|---|
| 雷柏 VT2 MAX | 有线 | `24AE:4623` |
| 雷柏 VT2 MAX | 2.4G 接收器 | `24AE:1423` |

其他型号目前不支持。

## 安全

本驱动只发送设置鼠标所需的读写命令，**从不发送**恢复出厂设置、进入引导程序或固件升级命令，也不提供固件升级功能。`rapooctl` 命令行工具只读取，不写入。

## 系统要求

- Apple 芯片的 Mac，macOS 13 或更高版本。Liquid Glass 效果按 macOS 26 设计。
- 构建需要 Go 1.27.3 或更高版本。MyGo 已作为 Go tool 写在 `go.mod` 中，无需单独安装。

## 构建与运行

```sh
git clone https://github.com/anyin233/rapoo-mouse-driver.git
cd rapoo-mouse-driver
tools/build.sh
open "build/darwin-arm64/Rapoo Mouse Driver.app"
```

`tools/build.sh` 构建应用，并用只要求 bundle identifier 的指定要求做 ad hoc 签名。这样重新构建后，macOS 仍会保留已授予的“输入监控”权限。

### 授权“输入监控”

macOS 只允许获得“输入监控”权限的应用读写鼠标的设置接口。首次运行时，在“系统设置 › 隐私与安全性 › 输入监控”中打开 Rapoo Mouse Driver，然后在应用中点“重试”或重新启动应用。

### 产品图片

设备概览页可以显示鼠标的产品照片。这些照片来自雷柏官方应用，不包含在本仓库中，没有它们时应用会按所选颜色绘制鼠标。如果你有这些图片，把它们放进 `internal/app/assets/`，命名为 `vt2max_1.png` 到 `vt2max_6.png`，再重新构建（详见该目录下的 README）。

## 命令行工具

`rapooctl` 在终端中查看鼠标信息，只读取，不写入：

```sh
go run ./cmd/rapooctl list         # 列出鼠标的 HID 接口（无需权限）
go run ./cmd/rapooctl info         # 固件、配置和当前配置的设置
go run ./cmd/rapooctl read 0x880 16  # 以十六进制显示 EEPROM 中的字节
go run ./cmd/rapooctl watch        # 持续打印状态报告（Ctrl-C 停止）
```

除 `list` 外，运行 `rapooctl` 的终端需要“输入监控”权限。

## 开发

```sh
go vet ./...
go test ./...
```

测试使用模拟的鼠标（`internal/device/devicetest`），不需要连接真实设备。

| 目录 | 内容 |
|---|---|
| `main.go` | 窗口、菜单栏图标、外观与程序坞 |
| `internal/app` | 界面与状态：各页面、点阵云团背景、Liquid Glass 面板 |
| `internal/device` | 与鼠标通信：读写配置、宏、配对 |
| `internal/proto` | VT2 MAX 的通信协议与内存布局 |
| `internal/hid` | macOS IOKit HID 访问 |
| `internal/keymap` | 按键码表（由 `tools/gen_keymap.py` 生成） |
| `internal/macos` | macOS 指针速度设置 |
| `cmd/rapooctl` | 只读的命令行工具 |
| `tools/icon/draw.py` | 绘制应用图标 |

重新绘制应用图标：

```sh
uv run --with numpy --with pillow python tools/icon/draw.py resources/icon.png
```

## 许可证

本项目以 [MIT 许可证](LICENSE) 发布。许可证只涵盖本仓库中的代码与图标，不包括雷柏的商标和产品图片。
