# 移动端结构与桌面边界

Lilt 最初是桌面客户端，移动端（Android 与 iOS）作为同一应用在移动平台上的界面与生命周期适配加入。三者共用业务状态、播放器与 QQ 音乐接口，只在入口、窗口生命周期、原生模块和视图层按平台分流；Android 与 iOS 的差异集中在系统媒体控制、应用内更新安装与构建签名上。

## 目录与文件分工

非 UI 分层保持平台无关，移动端直接复用：

- `internal/player/`：播放、缓存、淡入淡出
- `internal/qqmusic/`：接口、登录、鉴权与模型
- `internal/lyrics/`：歌词解析与 QRC 解密
- `internal/network/`：代理等网络适配
- `internal/mobilemedia/`：系统媒体控制原生模块——Android 的 MediaSession、媒体通知与前台播放服务（Kotlin），以及 iOS 的 Now Playing、远程控制命令与 AVAudioSession（Swift）
- `internal/mobileupdate/`：Android 应用内更新安装原生模块——声明 `REQUEST_INSTALL_PACKAGES` 权限，通过 `FileProvider` 拉起系统安装器并引导开启“安装未知应用”权限（Kotlin）
- `cmd/` 与 `scripts/`：探针/工具与构建脚本（Android 真机安装脚本为 `scripts/android-install.ps1`；iOS 用 `go tool mygo build -platform ios` 或 `ios/simulator` 构建，需 macOS 与 Xcode，见 `README.md`）

`internal/app/` 是单包，共享状态与桌面/移动端视图放在一起，按文件名区分职责：

| 文件 | 职责 |
|------|------|
| `app.go` | `app` 状态、公共方法、`Run()` 公共启动流程与 `newApp` / `initPlayer` |
| `app_mobile.go` | 移动端启动前设置与窗口/前后台生命周期（`prepareMobile`、`startMobile`） |
| `mobile_media.go` | 移动端系统媒体控制桥接（Android / iOS）：播放器状态同步与通知/锁屏/媒体按键控制分发 |
| `app_desktop.go` | 桌面端启动前设置与窗口/托盘/桌面歌词等初始化（`prepareDesktop`、`startDesktop`） |
| `ui_main.go` | 视图入口，按 `a.mobile` 分发到 `mobileView()` 或 `mainView()` |
| `ui_mobile.go` | 移动端主壳、页面切换、底部 Dock、迷你播放条、搜索栏、通用移动端辅助 |
| `ui_mobile_liquid.go` | 移动端底部导航液态玻璃镜片材质、按压光效与切换动画 |
| `ui_mobile_search.go` | 移动端搜索内联建议：纯文字统一列表、关键词高亮、歌单歌曲匹配、滚动收起键盘与硬件键盘高亮 |
| `ui_mobile_home.go` | 移动端首页、榜单、歌单广场与移动端卡片 |
| `ui_mobile_library.go` | 移动端“我的”：个人资料、喜欢/最近入口、快捷列表与歌单封面条 |
| `ui_mobile_recent.go` | 移动端“最近播放”页、曲目计数页头与播放操作 |
| `ui_mobile_purchased.go` | 移动端“已购音乐”页、专辑网格与单曲列表 |
| `ui_mobile_player.go` | 移动端全屏播放页、封面/歌词切换、转场与移动端歌词样式 |
| `ui_mobile_queue.go` | 移动端播放队列面板与手势排序/滑出 |
| `ui_mobile_settings.go` | 移动端设置页、软件更新状态行与移动端选择器 |
| `ui_mobile_update.go` | 移动端在线更新底部弹窗、更新日志卡片与下载进度交互 |
| `updates_mobile.go` | 移动端在线更新检查（`update-mobile.json` 与 GitHub API 回退）以及 Android APK 下载校验与安装桥接；iOS 仅检测版本并引导前往 GitHub 发布页 |
| `ui_mobile_tracks.go` | 移动端歌曲行、集合页头、歌曲操作面板与各页面移动端页头 |
| `ui_mobile_local.go` | 移动端“本地与下载”页、已下载/已缓存切换与清理动作 |
| `ui_mobile_skeleton.go` | 移动端骨架屏 |
| `home_cache_mobile.go` | 首页下拉刷新状态机与挂起刷新处理 |
| `ui_mobile*_test.go` | 移动端交互与布局测试；帧预算测试仍保留在 `perf_test.go` |

桌面端专用文件（`desktop_lyrics*`、`taskbar_lyrics*`、`notch*`、`tray.go`、`window_state*` 等）继续留在 `internal/app/`，由运行时判断跳过，无需为移动端拆包。

## 平台判定与边界约定

- 平台在 `Run()` 中一次性判定：`runtime.GOOS == "android" || runtime.GOOS == "ios"`，写入 `a.mobile`，此后视为只读。
- 共享文件（`ui_album.go`、`ui_artist.go`、`ui_daily.go`、`ui_pages.go`、`ui_like.go`、`ui_skeleton.go`、`ui_nowplaying.go` 等）保留桌面实现；移动端分支只做单行转发，例如：

  ```go
  if a.mobile {
      return a.mobileAlbumHeader(al)
  }
  ```

  具体移动端布局和交互放到 `ui_mobile*.go` 的辅助函数里，避免移动端改动散进桌面文件。极小的平台开关（把 `a.mobile` 作为布尔参数或读取移动端常量）可以留在共享文件。
- 移动端辅助函数统一使用 `mobile` 前缀（不使用 `phone` 前缀），便于检索和归类。
- 移动端专用状态机放在独立文件（如 `home_cache_mobile.go`），共享文件仅保留对它的调用。
- 共享核心层（`player`、`qqmusic`、`lyrics`、`network`）不感知移动端；平台差异留在 `internal/app` 内。
- 不为移动端单独拆 Go 子包：`app` 的方法、状态和视图闭包高度耦合，拆包需要大量导出并增加循环依赖风险。

## 移动端交互要点

- 安全区：页面顶部/底部留白使用 `ui.Current().SafeArea()`；底部 Dock 与滚动内容使用 `mobileBottomInset()`、`mobileInsets()`。
- 状态栏：滚动内容滑入状态栏下方时使用顶部渐隐模糊带 `mobileStatusScrim()`；首页/我的/设置随滚动渐显，合集、榜单与歌单广场的固定控件叠在遮罩上方，全屏播放页将系统栏图标切换为浅色。
- 边缘渐隐：移动端歌词与播放队列通过 `mobileEdgeFadeMask()` 在滚动容器边缘渐隐；队列遮罩作用于整个列表区域，拖拽浮层和左滑删除操作共享同一渐隐，且不参与点击命中测试。
- 返回键：用 `ui.KeyBack` 处理页面返回、全屏播放关闭和弹窗关闭（共享弹窗通过 `mobileDialogBack` 绑定）。
- 触摸：列表/播放器的手势处理保留在 `ui_mobile*.go`；移动端不显示桌面端的定位当前歌曲按钮、悬停效果等指针交互。
- 启动流程：移动端跳过单实例锁、旧数据迁移、托盘和桌面歌词初始化；启动后台更新检查（读取 `update-mobile.json` 并支持 GitHub Releases API 回退），并通过 `mygo.Power.OnSuspend` / `OnResume` 保存会话、恢复界面及在授权“安装未知应用”返回后自动续接 APK 安装。应用内下载与安装仅 Android 支持；iOS 检测到新版本后弹出更新提示，操作按钮打开 GitHub 发布页，由用户自行获取安装包。
- 系统媒体控制：Android 播放时通过 `internal/mobilemedia` 发布 MediaSession、媒体通知和前台播放服务；iOS 通过同一接口发布 `MPNowPlayingInfoCenter` 元数据并接收 `MPRemoteCommandCenter` 命令。通知栏、锁屏、控制中心和耳机媒体键的播放、暂停、上一首、下一首、拖动进度及随机播放都驱动现有播放器；Android 额外提供通知栏喜欢/取消喜欢动作，iOS 不虚构锁屏喜欢按钮。iOS 的 `AVAudioSession` 使用 `.playback` 类别，并在 `mygo.json` 的 `ios.backgroundModes` 中声明 `audio` 以支持后台播放；`Clear()` 只清理系统媒体信息与命令，不主动停用仍在播放的音频会话。

## 新增移动端功能检查清单

1. 新移动端界面或辅助函数放入对应 `ui_mobile*.go`（或新建 `ui_mobile_<主题>.go`），使用 `mobile` 前缀。
2. 共享页面需要移动端差异时，只保留单行分发；不要在两处各写一份桌面/移动端实现。
3. 新移动端状态放 `app` 字段或独立移动端状态文件，避免污染共享缓存/播放逻辑。
4. 测试写入 `ui_mobile*_test.go`；不要改动 `perf_test.go` 的桌面帧预算测试，移动端帧预算按既有约定放在其中。
5. 构建与真机安装：Android 见 `scripts/android-install.ps1` 与本地 `docs/local/android-build.md`；iOS 需 macOS 与 Xcode，使用 `go tool mygo build -platform ios`（真机 `.ipa`）或 `ios/simulator`（模拟器 `.app`），详见 `README.md` 的构建说明。
