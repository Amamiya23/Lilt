<div align="center">
  <img src="resources/icon.png" alt="Lilt" width="88" height="88" />
  <h1>Lilt</h1>
  <p><strong>基于 MyGo 构建的 QQ 音乐 Native UI 客户端，追求安静、轻量、流畅的原生体验。</strong></p>
  <p>
    <img src="https://img.shields.io/badge/Windows-2b2f36?style=flat-square&amp;logo=data:image/svg%2Bxml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCAxNiAxNiI%2BPHBhdGggZmlsbD0iI2U2ZWRmMyIgZD0iTTAgMGg3LjV2Ny41SDB6TTguNSAwSDE2djcuNUg4LjV6TTAgOC41aDcuNVYxNkgwek04LjUgOC41SDE2VjE2SDguNXoiLz48L3N2Zz4%3D" alt="Windows" />
    <img src="https://img.shields.io/badge/macOS-2b2f36?style=flat-square&amp;logo=apple&amp;logoColor=e6edf3" alt="macOS" />
    <img src="https://img.shields.io/badge/Linux-2b2f36?style=flat-square&amp;logo=linux&amp;logoColor=e6edf3" alt="Linux" />
    <img src="https://img.shields.io/badge/Android-2b2f36?style=flat-square&amp;logo=android&amp;logoColor=e6edf3" alt="Android" />
    <img src="https://img.shields.io/badge/iOS-2b2f36?style=flat-square&amp;logo=apple&amp;logoColor=e6edf3" alt="iOS" />
  </p>
  <p>
    <a href="#功能">功能</a> ·
    <a href="#构建">构建</a> ·
    <a href="CHANGELOG.md">更新日志</a> ·
    <a href="https://github.com/Amamiya23/Lilt/releases">下载</a> ·
    <a href="LICENSE">AGPL-3.0</a>
  </p>
</div>

<p align="center">
  <img src="assets/screenshots/desktop-home.webp" alt="桌面端首页" width="49%" />
  <img src="assets/screenshots/desktop-nowplaying.webp" alt="桌面端播放页" width="49%" />
</p>

<p align="center">
  <img src="assets/screenshots/mobile-home.webp" alt="移动端首页" width="19%" />
  <img src="assets/screenshots/mobile-library.webp" alt="移动端我的" width="19%" />
  <img src="assets/screenshots/mobile-player.webp" alt="移动端播放页" width="19%" />
  <img src="assets/screenshots/mobile-lyrics.webp" alt="移动端歌词" width="19%" />
  <img src="assets/screenshots/mobile-queue.webp" alt="移动端队列" width="19%" />
</p>

> **本项目与 QQ 音乐官方无关，音乐版权归各权利人所有。欢迎订阅会员支持官方。**

## 功能

| 领域 | 能力说明 |
| :--- | :--- |
| **发现与浏览** | 每日推荐、个性化推荐、场景与曲风电台、推荐歌单、歌单广场、排行榜与综合搜索 |
| **音乐库与同步** | QQ / 微信扫码及手机号短信登录，支持歌曲收藏、歌单新建与编辑、收藏歌单与专辑、已购音乐、最近播放跨设备同步与听歌记录上报 |
| **音质与离线** | 多档在线音质切换、音量平衡与播放淡入淡出；支持独立下载 |
| **本地音乐** | 本地音频导入与播放，支持读取元数据及在线信息匹配 |
| **沉浸播放** | 专辑动态取色背景、逐字歌词与律动模式、波浪进度条、歌曲评论与流畅手势交互 |
| **桌面原生集成** | 浅色 / 暗色外观同步、桌面歌词、Windows 任务栏歌词与缩略图控制、macOS 刘海屏逐字歌词与静默在线更新 |
| **移动原生体验** | 液态玻璃 / 磨砂悬浮底栏与触感反馈、Android 媒体通知控制、iOS 锁屏播放控制与应用内在线更新 |

> [!NOTE]
> 未登录可直接浏览和播放 QQ 音乐允许匿名收听的歌曲。点击左下角（或移动端设置页）登录入口，即可使用手机 QQ / 微信扫码或手机号短信验证码登录。会员与版权权限由 QQ 音乐服务决定，无版权或受限曲目会自动置灰并跳过播放。

> [!TIP]
> **macOS 用户提示**：Lilt 恢复登录时，系统可能会请求访问钥匙串。确认应用来源可信后，输入 Mac 登录密码并点击「始终允许」。由于使用临时签名，更新版本后可能需要重新授权。

## 构建

需要 **Go 1.27.3+**。`vendor/` 已包含固定版本的依赖及本地补丁，桌面端无需 C 工具链。

构建移动端试用版需要额外环境：
- **Android**：Android SDK、NDK 与 JDK 17+（可通过 Android Studio 安装）；未配置签名时默认使用调试密钥签名。
- **iOS**：macOS 与 Xcode 环境（真机 `.ipa` 需配置签名）。

更新依赖或运行 `go mod vendor` 后，必须在项目根目录执行 `go run ./scripts/vendor-patches apply` 重建 `vendor/` 并重新应用 MyGo 和 FLAC 补丁，否则可能编译失败；只读校验用 `go run ./scripts/vendor-patches check`。详见 [本地补丁说明](patches/README.md)。

```bash
# 开发与验证
go tool mygo dev                                                  # 开发模式运行
go test ./internal/...                                            # 运行测试
go tool mygo vet .                                                # 静态检查

# 桌面端构建
go tool mygo build                                                # 构建当前平台到 build/
go tool mygo build -skip-installer -platform windows/amd64        # Windows 仅生成可执行文件（跳过 NSIS 安装包）
go tool mygo build -platform darwin/arm64,linux/amd64             # 指定目标平台（支持 windows/darwin/linux 的 amd64/arm64）

# 移动端构建
go tool mygo build -platform android/arm64 -o build/mobile-arm64  # Android 真机（生成 APK 和 AAB）
go tool mygo build -platform android/amd64 -o build/mobile-x64    # Android x86_64 模拟器
go tool mygo build -platform ios/simulator -o build/ios-sim       # iOS 模拟器 .app
go tool mygo build -platform ios -o build/ios                     # iOS 真机 .ipa（需配置签名）
```

> 说明：Windows 完整安装器需要 NSIS（Windows 上构建会自动下载，Linux 交叉构建需先安装 `nsis`）；macOS 的 `.dmg` 打包与签名需在 macOS 环境下执行。

## 致谢

- [MyGo](https://github.com/egoist/mygo)：原生 UI 与应用框架
- [mygo-cloudmusic](https://github.com/egoist/mygo-cloudmusic)：网易云原生界面与播放器
- [qq-music-api](https://github.com/Rain120/qq-music-api)：提供登录、个人内容获取、歌曲播放等能力
- [Linux DO](https://linux.do/) 社区

> 特别感谢 [Reims-Go](https://github.com/Nwflower/Reims-Go) 与 [iDroid](https://github.com/tiann/iDroid) 让我更方便地完成 macOS 和 iOS 的测试。

## 许可证

[AGPL-3.0](LICENSE)
