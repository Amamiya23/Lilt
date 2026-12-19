<div align="center">
  <img src="resources/icon.png" alt="Lilt" width="96" height="96" />
  <h1>Lilt</h1>
  <p><strong>基于 MyGo 构建的 QQ 音乐 Native UI 客户端，追求安静、轻量、流畅的原生体验。</strong></p>
  <p>
    <img src="https://img.shields.io/badge/Windows-0067C0?logo=data:image/svg%2Bxml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCAxNiAxNiI%2BPHBhdGggZmlsbD0id2hpdGUiIGQ9Ik0wIDBoNy41djcuNUgwek04LjUgMEgxNnY3LjVIOC41ek0wIDguNWg3LjVWMTZIMHpNOC41IDguNUgxNlYxNkg4LjV6Ii8%2BPC9zdmc%2B" alt="Windows" />
    <img src="https://img.shields.io/badge/macOS-303030?logo=apple&amp;logoColor=white" alt="macOS" />
    <img src="https://img.shields.io/badge/Linux-FCC624?logo=linux&amp;logoColor=black" alt="Linux" />
  </p>
  <p>
    <a href="#功能">功能</a> ·
    <a href="#构建">构建</a> ·
    <a href="https://github.com/Amamiya23/Lilt/releases">下载</a> ·
    <a href="LICENSE">AGPL-3.0</a>
  </p>
</div>

<p align="center">
  <img src="assets/screenshot.png" alt="Lilt 界面预览" width="92%" />
</p>

## 功能

- QQ / 微信扫码登录
- 每日推荐、个性化歌曲、推荐歌单、歌单广场、排行榜、我的歌单
- 搜索单曲、歌手、专辑，支持搜索联想
- 在线播放受支持的音乐，支持音质切换
- 音量平衡模式，减小不同歌曲之间的音量差异
- 外部歌词：桌面歌词、Windows任务栏歌词、macOS 刘海屏歌词

> 未登录可浏览和播放 QQ 允许匿名收听的歌曲。左下角「登录 QQ 音乐」可选择使用手机 QQ 或微信扫码。会员与版权权限由 QQ 音乐服务决定。

> **macOS 用户提示**　Lilt 恢复登录时，系统可能会请求访问钥匙串。确认应用来源可信后，可输入 Mac 登录密码并点击「始终允许」。由于使用临时签名，更新后可能需要重新授权。

## 构建

需要 Go 1.27.3+。`vendor/` 已包含固定版本的依赖及本地补丁。桌面端无需 C 工具链。构建 Android 试用版还需要 Android SDK、NDK 和 JDK，可通过 Android Studio 安装。未配置签名时，MyGo 使用调试密钥签名。

更新依赖或运行 `go mod vendor` 后，必须在项目根目录运行 `go run ./scripts/vendor-patches apply`，重建 `vendor/` 并重新应用 MyGo 和 FLAC 补丁，否则可能编译失败。只读校验用 `go run ./scripts/vendor-patches check`。详见[本地补丁说明](patches/README.md)。

```bash
go tool mygo dev                                             # 开发模式运行
go tool mygo build                                           # 构建当前平台到 build/
go tool mygo build -skip-installer -platform windows/amd64   # Windows 仅生成可执行文件（跳过 NSIS 安装包）
go tool mygo build -platform darwin/arm64,linux/amd64        # 指定目标平台（支持 windows/darwin/linux 的 amd64/arm64）
go tool mygo build -platform android/arm64 -o build/mobile-arm64  # Android 手机，生成 APK 和 AAB
go tool mygo build -platform android/amd64 -o build/mobile-x64    # x86_64 模拟器
go tool mygo build -platform ios/simulator -o build/ios-sim       # iOS 模拟器 .app
go tool mygo build -platform ios -o build/ios                     # iOS 真机 .ipa（需配置签名）
go test ./internal/...                                       # 运行测试
go tool mygo vet .                                           # 静态检查
```

> 说明：Windows 完整安装器需要 NSIS（Windows 上构建会自动下载，Linux 交叉构建需先安装 `nsis`）；macOS 的 `.dmg` 打包与签名需在 macOS 环境下执行。

## 致谢

- [MyGo](https://github.com/egoist/mygo)：原生 UI 与应用框架
- [mygo-cloudmusic](https://github.com/egoist/mygo-cloudmusic)：网易云原生界面与播放器
- [qq-music-api](https://github.com/Rain120/qq-music-api)：提供登陆、个人内容获取、歌曲播放等
- [Linux DO](https://linux.do/) 社区

**本项目与 QQ 音乐官方无关，音乐版权归各权利人所有。**

## 许可证

[AGPL-3.0](LICENSE)
