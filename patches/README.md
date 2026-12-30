# 本地依赖补丁

仓库中的 `vendor/` 已包含 [MyGo v1.0.0-beta.19](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.19) 的 6 份补丁和 FLAC v1.0.14 的 1 份补丁。正常构建无需重复应用。

## 校验与重建

在项目根目录运行，Windows、macOS 和 Linux 使用相同命令。需要 Go 和 Git。模块缓存不完整时先运行 `go mod download`。

```sh
go run ./scripts/vendor-patches check   # 只读校验
go run ./scripts/vendor-patches apply   # 重建整个 vendor，应用补丁并校验
```

- `check` 核对 `go.mod`、`vendor/modules.txt` 和补丁文件名，拒绝孤儿补丁和跨补丁重复修改。它使用临时的模块文件副本和 `go mod vendor -o` 生成干净基线，按顺序重放补丁，并在工作区反向检查。最后逐文件比对两个模块的完整目录，包括未打补丁的源码、嵌入资源和许可证。仅文本 CRLF/LF 差异单独计数，不算漂移。文件增删、内容变化、过期的 `index` 哈希或偏移的 hunk 都会使校验失败。
- `apply` 会覆盖整个 `vendor/`，先保存需要保留的手工改动。工具运行 `go mod vendor`，移除上游夹带的 `mygo.test`、`text.test`、`ui.test`，依次处理 MyGo 和 FLAC。每个模块内按文件名字典序逐份检查、应用，最后自动执行 `check`。单独运行 `go mod vendor` 会丢失本地补丁。
- 升级依赖时，先核对上游已合入的修复，再从新版本干净源码重新生成仍需保留的 Git 补丁。文件名使用 `<模块简称>-<锁定版本>-<用途>.patch`，路径相对模块根目录，保留 Git 的 `index` 行。若 Go 因旧 `vendor/modules.txt` 与新 `go.mod` 不一致而拒绝启动工具，可运行 `go run -mod=readonly ./scripts/vendor-patches apply`。

## MyGo 补丁

| 补丁 | 用途 |
| --- | --- |
| `mygo-v1.0.0-beta.19-tray-check.patch` | Windows 11 自绘托盘菜单的勾选标记靠右，所有菜单项文字左对齐。透明菜单按绘制前后的颜色变化保留文字，兼容 GDI 未清零 Alpha 的情况（#30）。 |
| `mygo-v1.0.0-beta.19-radix-color-swatches.patch` | ColorPicker / ColorWell 内置色块使用 Radix Colors 第 9 阶与黑色端点，保留自选色及透明度。 |
| `mygo-v1.0.0-beta.19-linux-layer-drag.patch` | 以 GTK 4 提供的显示器逻辑坐标约束面板拖动，并在显示器几何变化后通知应用。 |
| `mygo-v1.0.0-beta.19-window-state-settle.patch` | 允许桌面歌词在移动或调宽停稳后保存窗口状态。 |
| `mygo-v1.0.0-beta.19-desktop-audio.patch` | 保留原采样率、可选预热、尾音排空及重开、ALSA 回退、暂停旧曲隔离、终止性 Shutdown、WSOLA 输出率步进，以及桌面高负载抗卡顿（Windows WASAPI MMCSS 实时线程优先级、事件驱动默认设备变更检测、免 `Gosched` 写入、无锁 `Position`/`Playing` 与 2 秒高优先级解码缓冲）。 |
| `mygo-v1.0.0-beta.19-render-resource-lifetime.patch` | 跨开关复用闲置遮罩，为固定坐标裁剪保留可复用尺寸，让 D3D11、GL、Metal 和 Vulkan 清理退场的临时纹理及离屏层，并在 Windows D3D11 闲置或遮挡时回收离屏纹理、画布、临时模糊目标、闲置 CPU 遮罩并调用 `IDXGIDevice3::Trim`；闲置清理保留最新帧图片纹理以避免恢复窗口时同步重解码。 |

`windows-state-compat` 已迁回 [应用层窗口状态迁移](../internal/app/window_state.go)，在 MyGo 读取窗口状态前处理旧版 `windowsBounds`，优先保留有效的上游像素尺寸。
MyGo 1.0 原生窗口的保留场景使用 `Kept` 路径，实测 `glyph-color-damage` 的逐操作比较分支零命中，已移除该补丁。旧版脏区面积的测量结果不适用于当前路径。

v0.11.0 已包含 Windows 合成器与原生 UI 渲染器共享硬件 D3D11 设备的
[上游 PR #2596](https://github.com/egoist/mygo/pull/2596)，由正式版接替原 `windows-shared-d3d11` 本地补丁。

v0.9.2 已包含上游 Tester 同名内联链接目标修复（#1488）和解析裁剪优化（#1489），
因此移除 `tester-label-target`、`analytic-clip` 两份本地补丁。新版按后端能力处理
连续圆角：Metal 支持解析，其他后端继续使用遮罩。位图解码复用提案（PR #39）经评估已关闭/不采纳，不纳入本地补丁。

## FLAC 解码补丁

`flac-v1.0.14-reuse-samples.patch` 允许连续播放复用每声道的整数样本缓冲。
普通解码入口和 seek 探测仍使用独立的样本。

## v1.0.0-beta.19 升级

- Windows 和 Linux 窗口持续隐藏 30 秒后，上游释放渲染器，并在所有窗口都不再需要共享设备时释放设备（[#4914](https://github.com/egoist/mygo/pull/4914)）。本地补丁继续处理短时遮挡、可见窗口闲置和播放页收起时的资源回收。窗口重新显示时，已释放的渲染器由上游重建。
- 渲染补丁按新版 D3D11 和 GL 源码重新生成，保留上游统一使用 `Present1` 的路径。其余 5 份 MyGo 补丁内容不变。

## v1.0.0-beta.18 升级

- Linux 面板在相对指针和窗口本地坐标两条拖动路径汇合后，按显示器逻辑边界约束整个面板。调整大小沿用上游工作区限制。
- Vulkan 沿用新版局部重绘和实例上传流程，在提交绘制后回收退场的临时纹理与画布。

## v1.0.0-beta.17 升级

- 上游平滑定位使用当前锚点和典型行高估算未测量行的位置，Windows 自绘菜单采用 96 DIP 最小宽度（[#4424](https://github.com/egoist/mygo/pull/4424)）。移除 `virtual-list-glide` 和 `windows-menu-min-width`，已在锁定版本运行 `TestListSmoothScrollTo*` 和 `TestMenuItemMinWidth` 验证。
- D3D11 资源回收沿用上游对 BGRA 视频帧的识别，跳过这类纹理的普通图片恢复检查。

## v1.0.0-beta.15 升级

- 上游已合并本仓库提交的 [触摸与手写笔交互玻璃按压光](https://github.com/egoist/mygo/pull/4175) 和 [移动端后台音频与系统媒体控制插件](https://github.com/egoist/mygo/pull/4136)。这两项不覆盖现有 6 份本地补丁：应用继续通过 `internal/mobilemedia` 保留通知栏喜欢、随机播放和自定义图标，自定义底部导航镜片也继续保留应用内的触摸点跟踪。
- 桌面音频补丁适配上游插值行缓存与重采样重构（[#4026](https://github.com/egoist/mygo/pull/4026)、[#4109](https://github.com/egoist/mygo/pull/4109)），仍按实际输出采样率计算淡入淡出、预热、尾音排空与 `Shutdown`。
- Linux 面板补丁适配上游调整大小工作区边界（[#4124](https://github.com/egoist/mygo/pull/4124)），继续约束面板拖动、监听显示器几何变化并保护无显示器位置。
- 渲染资源补丁适配新版 D3D11 帧节奏、GL 图像着色器与 Vulkan 离屏路径，保留闲置遮罩复用、瞬态资源清理、D3D11 遮挡/闲置回收和最新帧图片纹理。
- 虚拟列表补丁继续提供平滑定位；上游 [#3372](https://github.com/egoist/mygo/pull/3372) 的无动画 `ScrollTo` 直达不覆盖应用的平滑定位路径。
- Windows amd64 完成本地构建、全量测试、`mygo vet`、本地补丁回归和内存基线对照（各阶段均未超过 20MB 阈值）；Linux amd64、macOS arm64 完成应用交叉编译，Linux layer 测试与 macOS 音频测试完成交叉编译。

## v1.0.0-beta.14 升级

- 上游已合并 [Wayland 面板状态与穿透提交](https://github.com/egoist/mygo/pull/3754) 和 [任务栏缩略图非零 `lParam` 点击](https://github.com/egoist/mygo/pull/3748)，移除对应两份本地补丁；上游也提供 `windows.icon` 自定义 `.ico` 支持。
- 上游新增 Direct3D 11 `TrimIdle` 与共享设备 `IDXGIDevice3::Trim`（[#3655](https://github.com/egoist/mygo/pull/3655)）。本地补丁沿用上游清理流程，同时保留最新帧图片纹理，避免恢复窗口时同步重解码封面导致 Go 堆峰值；遮罩复用、瞬态资源回收、遮挡释放和离屏图片预算继续保留。
- 桌面音频补丁移植到上游 Kaiser-sinc 重采样（[#3863](https://github.com/egoist/mygo/pull/3863)、[#3923](https://github.com/egoist/mygo/pull/3923)）和解码器资源关闭路径（[#3621](https://github.com/egoist/mygo/pull/3621)），保留原采样率协商、预热、尾音排空、ALSA 回退、旧曲隔离、`Shutdown` 与速度步进。`Secrets.Set` 新增可选参数，应用的会话密钥接口同步适配。
- Windows amd64 完成构建、全量测试、`mygo vet`、本地补丁回归和内存基线对照；Linux amd64 与 macOS arm64 做交叉编译。

## v1.0.0-beta.13 升级

- 上游已提供 [`ui.TextLayout`](https://github.com/egoist/mygo/pull/3553) 和 [macOS 开发图标选择与监听](https://github.com/egoist/mygo/pull/3554)，移除对应两份补丁。[Windows 弹层材质](https://github.com/egoist/mygo/pull/3555) 也改用上游实现，保留任务栏缩略图点击修复。
- 遮罩沿用上游的整数平移复用和跨画布共享策略。仅在非共享缓存中按预算复用闲置缓冲。D3D11 的空闲清理针对已被回收的图片，仍需在绘制后释放退场的临时资源。

## v1.0.0-beta.12 升级

- 桌面音频沿用上游的采样率协商、解码错误报告和跳转平滑处理。主曲目恢复播放时重新取得优先权，支持最高 384 kHz。设备拒绝原采样率时，混音、预热和淡入淡出均按实际输出采样率计算。
- macOS 开发图标监听保留新版 iOS 图标监听和最低系统版本检查。Vulkan 在新版纹理上传路径中继续标记和清理临时纹理。
- Windows amd64 完成构建、全量应用测试、MyGo vet 和本地补丁回归。Linux amd64 与 macOS arm64 仅做交叉编译。

## 历史升级验证

以下数量和测试结果对应各次升级当时的版本，当前补丁以文首清单为准。

### v1.0.0-beta.9

- 十份 MyGo 补丁只更新文件名，补丁内容原样保留。与 FLAC 补丁一并通过反向检查，在干净 vendor 重放后 1,831 个文件逐字节一致。
- 上游字形 atlas 保留仍通过已有的 atlas 更新检查触发重绘，颜色脏区补丁继续处理 atlas 稳定时的逐操作比较。歌词沿用 `ui.TextLayout` 别名和 `Painter.TextColored`，封面墙沿用 Lilt 的悬停处理。
- Windows amd64 上的 `go tool mygo vet .`、`CGO_ENABLED=0 go test ./...`、MyGo 音频、窗口状态、开发图标、字形脏区、遮罩和 D3D11 像素回归通过。歌词使用 Lilt 保留布局回归和上游文本布局测试验证。
- Windows amd64 原生构建及 Linux amd64、macOS arm64 交叉构建通过。Linux 面板、音频和 Vulkan 回归及 macOS 音频测试也已交叉编译。

### v1.0.0-beta.8

- 重建 vendor 后保留十份 MyGo 补丁和独立 FLAC 补丁。干净副本重放后的 vendor 逐文件一致，十份 MyGo 补丁的反向检查通过。
- 适配 beta.8 的 UI 检查：设置页和任务栏歌词控件复用现有深浅色状态，探针、按钮悬浮及每日推荐卡片在绑定或绘制时读取窗口状态。
- `go tool mygo vet .` 及 MyGo 音频、字形、Linux 面板和开发图标相关测试通过。
- Linux 环境全量测试中的双行歌词字体高度和缓存淘汰测试在 beta.2 基线也能复现；没有为升级改变这两个测试。Windows/macOS 原生 UI 和音频行为需另验。

### v0.10.0

九份本地补丁继续适用。macOS 开发图标补丁已适配新版文件监听，
保留对生产图标和 `-dev` 图标的监听，以及上游新增的 Android 和 iOS 资源监听。

- 九份补丁均通过正向重放与反向检查，重放结果与项目 `vendor` 一致（忽略行尾）。
- UI 迁移工具只产生空白变化。`go tool mygo vet .`、Windows amd64、Linux amd64 和 macOS arm64 构建均通过。
- MyGo 本地补丁回归连续五次通过，包含 Windows D3D11 像素测试。Linux 和 macOS 做了交叉编译。
- 应用全量测试中的 `TestPurchasedDiskCacheOfflineAndRefresh` 会偶发只读回第一页；在升级前的 v0.9.2 上复现了同样的失败。单独跳过该用例后，其余应用测试全部通过。

### v0.9.2

- `go tool mygo migrate-ui -write ./internal` 和 `./cmd` 均未产生语义变更；已恢复无关行尾变化。
- 8 份补丁在干净 v0.9.2 源码上逐份检查、应用，49 个文件与 vendor 一致（忽略 CRLF/LF）；全部反向检查通过，vendor 无未归档本地差异。
- `CGO_ENABLED=0 go test ./...`、`go tool mygo vet .` 通过。
- 本地 audio、GPU / scene / D3D11、保留文本着色、旧窗口格式及 macOS 图标回归均连续 5 次通过。
- 应用播放页、快捷键、取消拖动和桌面歌词回归连续 5 次通过；固定模块的上游 Tester 内联链接回归连续 5 次通过，上游 GPU 全包通过。
- 新版 `TestDownsample*` 在隔离输出的本地音频副本上连续 5 次通过，覆盖混叠抑制、通带/阻带、跨块、变速及零分配。
- Windows amd64、Linux amd64、macOS arm64 应用构建通过；Linux amd64/arm64 layer 测试、Linux amd64/macOS arm64 audio 测试交叉编译通过。

本轮 Windows D3D11 有原生像素测试；Linux / macOS 未做真机音频或 GUI 验收，
未运行竞态检测。未生成安装器，未提交、推送或发布。验证产物在忽略目录
`build/mygo-v0.9.2-upgrade/`。

## Linux 面板的逻辑坐标

MyGo 1.0 的 Linux 后端使用 GTK 4 和 `libgtk4-layer-shell.so.0`。GTK 4.14 已把 Wayland `xdg-output` 的逻辑坐标作为 GDK 显示器几何。面板定位、恢复和拖动由同一组逻辑坐标驱动。现在可以用 GTK 自带的协议读取，保留本地的拖动边界及几何变化通知。

[gtk4-layer-shell 1.3.0](https://github.com/wmww/gtk4-layer-shell/blob/v1.3.0/src/xdg-surface-server.c#L142-L161) 向 GTK 模拟的 `xdg_toplevel` 发送全屏标志，导致 MyGo 跳过普通窗口边界的保存。仅对使用 layer-shell 的面板过滤该标志，创建时也忽略旧记录中的 `fullScreen`。原有坐标和尺寸仍由 `StateKey` 恢复，下次保存时会自动清除错误标志。

暂停播放时，歌词画面可能长时间不变，GTK 会推迟提交新的鼠标输入区域。`SetIgnoreMouseEvents` 在 layer surface 的穿透状态切换时调用一次 `gtk_widget_queue_draw`。不在 `applyInputShape` 中请求重绘，因为布局和映射时也会重新应用输入区域。用[桌面歌词探针](../docs/linux-desktop-lyrics.md#故障反馈)的 `idle-locked` 和 `idle-unlocked` 阶段检查提交时机。

## Windows 混合 DPI 窗口恢复

v0.8.1 已包含上游原生像素坐标恢复，包括在目标屏幕创建 HWND，避免
`WM_DPICHANGED` 再次缩放已换算尺寸。因此移除原 v0.7.4 Windows 平台算法补丁，
仅保留旧 `windowsBounds` 数据的读取兼容，避免升级后丢失保存的位置。
`scripts/check-window-state` 已使用上游 `PixelX/Y/Width/Height`。

原生检查使用内存状态库与隐藏窗口，不访问用户窗口配置、不修改系统缩放。
需要至少两块不同 DPI 的显示器；缺少条件时默认跳过并退出 2，
可用 `-require-mixed=false` 接受跳过。

```powershell
$env:CGO_ENABLED = "0"
go test ./...
go tool mygo vet .
go test ./internal/app -run TestMigrateWindowStates
go test github.com/egoist/mygo -run TestWindowStateSavesOnSettlement
go test -mod=mod github.com/egoist/mygo/ui -run TestTesterClicksInlineLinkWithParagraphLabel -count=5
go test github.com/egoist/mygo/cmd/mygo -run 'Test(DevConfigMacOSIcon|DevSessionMacOSICNS|BuildInputsMacOSIcon)$' -count=5
go test github.com/egoist/mygo/audio -count=5
go run ./scripts/check-window-state -cycles 20
go run ./scripts/check-memory -save build/mem-before.json   # 升级 MyGo 前记录基线
go run ./scripts/check-memory -compare build/mem-before.json -max-delta 20   # 升级后对照回归
```

Linux 目标机可运行 `go test github.com/egoist/mygo/internal/linux -run TestLayer`。
实际 Wayland 桌面拖动、macOS 图标及 GPU 渲染仍需在对应平台验收。

## 桌面音频

正常退出使用接口 `audio.Shutdown(ctx context.Context, fade time.Duration) error`。
开启“播放操作淡入淡出”时，退出与暂停一致，采用 750ms 连续音乐淡出和余弦平滑包络；
关闭时传入零时长，不渲染音乐淡出，必要时只保留底层 5ms 防点击收尾。
非正 `fade` 均跳过音乐淡出。应用等待上限为淡出时长加 1 秒，开启时 1.75 秒，关闭时 1 秒。

## Linux 桌面歌词

在 v0.11.0 及更早使用 GTK 3 的版本中，KDE Wayland 在 150% 缩放时可能报告 1280×800 的屏幕，
而 KWin 的实际逻辑桌面为 1707×1067。layer-shell 面板启用后，补丁通过
独立 Wayland 事件队列读取 xdg-output v2 的逻辑坐标，统一面板拖动、
定位和工作区边界；缺少协议时保留 GTK 的原有坐标。
显示器增减、几何变化及面板重建会刷新坐标，普通窗口不主动加载此功能。
原生离线探针增加 `bottom-edge` 阶段与非 Windows 平台的边界诊断。

Lilt 的 Linux 歌词窗口另外使用 layer-shell 的 TOP 层，确保弹出菜单位于
歌词之上。KDE Wayland 下，应用通过 GIO / D-Bus 只读查询 Plasma 面板的
屏幕、边缘及厚度；查询在后台进行，窗口关闭时停止，不依赖 qdbus 命令。
缓存的可用区域用于拖动、恢复位置和调整歌词尺寸，并随面板配置更新。
`LILT_PLASMA_CHECK=1 go test ./internal/app -run 'TestDesktopLyrics(AvoidPlasmaTaskbar|PlasmaPanels)' -v`
可检查当前 Plasma 会话和面板避让。离线原生探针的 `unlocked-bottom-edge`
阶段覆盖解锁后的底边位置，手动入口「测试菜单」用于检查菜单覆盖顺序。

Linux 歌词锁定直接调用 MyGo v0.8.3 的 `Window.SetIgnoreMouseEvents`，
由框架记录状态并在 GTK realize / map 后重新应用空输入区域。
旧的应用侧 GDK 兼容实现只修改当时的输入区域，已移除，避免保持锁定
重新开启歌词后再次拦截下方窗口的鼠标。原生探针在各阶段打印
`lyrics-probe snapshot=... locked=...`，可配合 `WAYLAND_DEBUG=1` 检查
对应 layer surface 在 commit 时的 `set_input_region`，尤其是
`restored-locked` 和 `bottom-edge` 阶段。

## 播放页遮罩复用与临时资源回收

`render-resource-lifetime` 补充播放页反复展开、收起时的复用和退场行为。旧版 v0.8.3 的工作集和累计分配数字来自单机离线实验，当时的解析裁剪实现和渲染路径均已变化，无法据此估算当前版本的内存占用。

- 新建或扩容遮罩造成预算压力时，优先复用本帧未使用的闲置缓冲；本帧已被批次引用的遮罩不会覆盖。预算内的小型静态分支仍保留缓存。
- 固定坐标、无图片或渐变遮罩的裁剪保留纹理尺寸供收起及下次展开复用；viewport 缩小时夹紧，精确形状缓存命中也检查 viewport。变换、透视及图片/渐变遮罩保留上游的四分之一收缩规则。
- 生成的遮罩标记为 `Image.Transient`。D3D11、GL、Metal 和 Vulkan 四个 GPU 后端在完成构建、绘制或提交后释放退场的瞬态纹理和离屏资源。跳过重建的无变化帧保留当前资源，再次出现时可由 CPU 像素或 Canvas 场景恢复。
- Windows D3D11 补充闲置与遮挡回收：上游 `TrimIdle` 释放图片、画布、临时模糊/背景抓屏目标、构建器与扩散状态并调用 `IDXGIDevice3::Trim`，本地变体保留最新帧图片纹理，避免恢复窗口时同步重解码封面；`SetOccluded(true)` 在最小化或隐藏至托盘时额外释放画布、字形 atlas GPU 副本与 diff 状态（同样保留当前帧图片）；常规 `sweep` 将离屏可恢复图片纹理限制在 32 MiB 以内。
- 保留每 Builder 32 MiB 活跃期闲置 CPU 遮罩预算和普通图片原缓存策略，不新增 GPU 等待、不强制 GC、不修改动画或封面清晰度。瞬态遮罩间歇性退场后重现需要重新上传纹理。

以下命令分别检查共享遮罩逻辑和 Windows D3D11 资源回收。

```powershell
go test github.com/egoist/mygo/internal/gpu -run 'Test(Reopened|IdleMaskReuse|ClipMask|MovingAndPainted)' -count=5
go test github.com/egoist/mygo/internal/gpu/d3d11 -run TestTransientResources -count=5
```

## 外部歌词布局

本地补丁仅导出 `ui.TextLayout` 类型别名，供应用缓存整行布局。逐字着色使用 MyGo 1.0 自带的 `Painter.TextColored`。运行以下命令检查布局复用和缓存失效。

```sh
go test ./internal/app -run 'Test(LyricLayoutsRetainStableLayers|LyricLayoutCacheInputs|DesktopLyricLayoutsRefreshInputs|TaskbarLyricLayoutsRefreshInputs)$'
```
