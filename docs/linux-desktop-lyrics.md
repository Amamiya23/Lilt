# Linux 桌面歌词

## GTK 最低门槛

**Lilt 需要 GTK 4.14 或更高版本。** 以下是按官方仓库的 GTK 版本确定的最低门槛，建议使用仍在维护的系统版本。

| 发行版 | 最低版本 | GTK 版本 |
| --- | --- | --- |
| Fedora | 40（已停止维护） | 4.14.2 |
| RHEL / Rocky Linux / AlmaLinux | 10.0 | 4.16.7 |
| Debian Stable | 13（Trixie） | 4.18.6 |
| Ubuntu LTS | 24.04 | 4.14.2 |
| openSUSE Leap | 16.0 | 4.18.6 |

## 安装 gtk4-layer-shell

`gtk4-layer-shell` 用于 Wayland 下的歌词定位、拖动和位置恢复。**X11 无需安装，原生 GNOME Wayland 不支持此协议。** 旧版 GTK 3 的 `gtk-layer-shell` 不能替代它。

Ubuntu 24.04 及其下游发行版按当前登录的桌面会话判断：

| 桌面会话 | 发行版示例 | 是否需要安装 |
| --- | --- | --- |
| Plasma（Wayland） | Kubuntu、Ubuntu Studio、KDE neon（Noble 版） | 需要；若登录的是 Plasma（X11），可在登录界面切换 |
| Sway / COSMIC | Ubuntu Sway Remix / Pop!_OS 24.04 | 需要 |
| GNOME（Wayland） | Ubuntu 默认桌面 | 安装也无法启用 |
| X11 | Xubuntu、Lubuntu、Ubuntu MATE、Linux Mint 22.x 等的 X11 会话 | 无需安装 |

其他桌面（如 Hyprland）可运行 `wayland-info | grep -F zwlr_layer_shell_v1`。有输出表示当前合成器支持该协议。安装后请**完全退出 Lilt 再启动**。

| 发行版 | 安装命令 |
| --- | --- |
| Fedora | `sudo dnf install gtk4-layer-shell` |
| Debian 13、Ubuntu 26.04 LTS（启用 Universe） | `sudo apt update && sudo apt install libgtk4-layer-shell0` |
| Arch Linux | `sudo pacman -S gtk4-layer-shell` |
| openSUSE Tumbleweed | `sudo zypper install libgtk4-layer-shell0` |

<details>
<summary>RHEL / Rocky Linux / AlmaLinux 10：通过 COPR 安装</summary>

先用 `dnf list --showduplicates gtk4-layer-shell` 查询。若已有此包，直接执行 `sudo dnf install gtk4-layer-shell`。若没有，可参考以下 **AlmaLinux 10.3 x86_64** 实测命令，使用 [第三方 COPR](https://download.copr.fedorainfracloud.org/results/yselkowitz/wlroots-epel/epel-10-x86_64/)：

```bash
sudo dnf install epel-release dnf-plugins-core
sudo dnf copr enable yselkowitz/wlroots-epel epel-10-x86_64
sudo dnf install gtk4-layer-shell
```

RHEL 和 Rocky Linux 请先按 [EPEL 指南](https://docs.fedoraproject.org/en-US/epel/getting-started/) 配置软件源。上述 COPR 路径仅适用于 EL 10 x86_64。
</details>

<details>
<summary>openSUSE Leap 16.0 / 16.1：通过 OBS 安装</summary>

默认 OSS 仓库未提供 GTK 4 版，可使用 [X11:Wayland 社区仓库](https://build.opensuse.org/project/show/X11:Wayland)。将第一行设为当前 Leap 版本：

```bash
leap=16.0  # Leap 16.1 用户改为 16.1
sudo zypper addrepo -f -p 110 "https://download.opensuse.org/repositories/X11:/Wayland/$leap/" X11_Wayland
sudo zypper refresh X11_Wayland
sudo zypper install --from X11_Wayland libgtk4-layer-shell0
```

已核对两个版本的 x86_64 软件包，尚未在 Leap 桌面上实机验证。
</details>

<details>
<summary>Ubuntu 24.04 LTS 及其下游发行版：仅为 Lilt 加载运行库（amd64）</summary>

先用 `apt-cache policy libgtk4-layer-shell0` 查询。若下游仓库提供此包，优先用 APT 安装。Ubuntu 24.04 官方仓库没有此包，amd64 用户可从 [Ubuntu 26.04 官方 DEB](https://packages.ubuntu.com/resolute/amd64/libgtk4-layer-shell0/download) 提取运行库，无需添加其他版本的软件源：

```bash
(
  set -e
  test "$(dpkg --print-architecture)" = amd64
  dir="$HOME/.local/opt/lilt-gtk4"
  mkdir -p "$dir"
  cd "$dir"
  deb=libgtk4-layer-shell0_1.3.0-1_amd64.deb
  wget -O "$deb" "https://archive.ubuntu.com/ubuntu/pool/universe/g/gtk4-layer-shell/$deb"
  echo "58d6703d687637a60ae7664062d00d66e63d27a35acd891e8c0c01cf19a6e9fe  $deb" | sha256sum -c -
  dpkg-deb -x "$deb" .
)
```

完全退出 Lilt 后，每次用以下命令启动。若通过 `.deb` 安装 Lilt，将可执行文件路径换成 `/opt/lilt/lilt`。

```bash
LD_LIBRARY_PATH="$HOME/.local/opt/lilt-gtk4/usr/lib/x86_64-linux-gnu${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}" \
  "$HOME/.local/lilt.app/lilt"
```

该库不会随系统自动更新。此方法已在 Ubuntu 24.04.5 容器和虚拟 KWin 上验证，未逐一实测各下游桌面。
</details>

## 限制与局限

- **定位与置顶**：Wayland 下缺少运行库或[合成器协议支持](https://github.com/wmww/gtk4-layer-shell#supported-desktops)时，歌词退回普通窗口，位置和层级由桌面决定。即使启用 layer-shell，全屏应用也可能盖住歌词。
- **任务栏避让**：仅适用于能通过会话 D-Bus 访问 Plasma 面板的 KDE Plasma Wayland。短面板和自动隐藏面板也会预留整条屏幕边缘。
- **多显示器**：Wayland 拖动限于当前显示器。混合缩放或热插拔后，歌词位置可能需要重新调整。

## 故障反馈

请提供 Lilt 和系统版本、CPU 架构、桌面环境及版本、X11 或 Wayland 会话、GTK 和 `gtk4-layer-shell` 版本、显示器数量及缩放比例，并说明复现步骤、预期和实际结果。

- **位置丢失**：说明锁定状态，以及关闭重开歌词、重启 Lilt 或切换显示器后是否复现。
- **鼠标穿透异常**：暂停播放，右键点击 **Lilt 主窗口底部播放栏**的「桌面歌词」按钮切换锁定。锁定后应能点击下方窗口，解锁后应能立即拖动歌词。

<details>
<summary>维护者：运行离线探针</summary>

在项目根目录运行，探针使用独立配置：

```bash
WAYLAND_DEBUG=1 go run ./cmd/desktop-lyrics-probe \
  -output /tmp/lilt-lyrics-check -duration 23s -check \
  2>/tmp/lilt-lyrics-wayland.log
```

在 `native-report.json` 中比较 `locked-moved`、`reopened`、`restored-locked` 的 `X`、`Width` 和 `Y + Height`。检查 Wayland 日志中歌词窗口在 `idle-locked` 和 `idle-unlocked` 阶段是否分别提交了空输入区域和 `nil`，随后均应出现 `commit`。
</details>
