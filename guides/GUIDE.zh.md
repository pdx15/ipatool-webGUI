# 🖥️ ipatool GUI – 使用说明（简体中文）

🌍 其他语言：[说明书目录](README.md)

**ipatool** 的图形界面（GUI）让你无需命令行即可在 Windows、macOS 和 Linux 上搜索、获取授权并下载 Apple App Store 的 `.ipa` 安装包，并把它们安装到 iPhone、iPad 或 Apple TV 上。

---

## 🚀 一键启动

1. **解压压缩包**到任意文件夹。
2. **双击 `ipatool-gui.bat`**（或 `ipatool.exe`）。
3. 界面会在浏览器中自动打开。

## 🍎🐧 在 macOS 和 Linux 上运行

压缩包中已经包含程序需要的全部内容：Apple 工具、`usbmuxd` 及其依赖库。无需 Homebrew，也无需安装发行版软件包。

1. **下载对应系统的压缩包：** `…-arm64-macOS.tar.gz`、`…-amd64-macOS.tar.gz`、`…-amd64-linux.tar.gz`（x86_64）或 `…-arm64-linux.tar.gz`（ARM：树莓派、ARM 服务器、ARM 虚拟机）。
2. **解压后在文件夹内启动：** `./ipatool-gui.sh` —— 程序会在自身旁边查找 `tools/`。
3. **macOS：** 首次运行前清除一次隔离属性：`xattr -dr com.apple.quarantine .`
4. **Linux：** 首次启动时点击 **“启用 USB 访问”** —— 程序只会询问一次管理员密码，安装 udev 规则并启动随包附带的 `usbmuxd`。否则电脑通过数据线看不到 iPhone：这是唯一不能放进压缩包的步骤，因为它要写入 `/etc`。

> Linux 版本需要 glibc 2.31 或更高版本：Debian 11、Ubuntu 20.04、RHEL 9、Fedora 及更新版本，包括 ARM 版本。

---

## 1. Apple ID 账号

- 输入邮箱和密码；六位两步验证码会单独弹窗询问。
- 本地钥匙串的口令由界面自动生成，不需要打开终端，也不是你的 Apple ID 密码。
- 登录后会开始加载该账号的购买记录，会话会保留到下次启动。

## 2. 应用搜索

- 搜索框支持应用名称、Bundle ID 或 App Store 链接（`https://apps.apple.com/app/id…`）。
- 可用 iPhone、iPad、Apple TV 筛选。
- 每行显示图标、价格、版本和 Bundle ID，并提供**下载**、获取授权和**版本**。
- 除了当前应用，还附带已从 App Store 下架应用的目录。

## 3. 直接下载

- 输入 Bundle ID 或数字 App ID 后开始下载。
- 可指定版本 ID 以获取旧版本。
- 安装包会保存到字段中显示的库文件夹，授权会自动获取。
- 不手动命名时，文件名由应用名、版本、最低系统版本和 Apple ID 中 `@` 之前的部分组成，例如 `Pinterest_14.39_iOS16.0_spdx15.ipa`。

## 4. 批量下载

- 粘贴列表或选择 `.txt` 文件：每行是名称和数字 App ID（`1Password 7: 568903335`），也支持 App Store 链接。
- 选择平台以及是否自动获取授权，然后点击**用 Apple ID 检查**：每个 ID 都走直接下载的路径，因此结果能说明真正能下载什么。
- 该账号未拥有的应用会单独列为已过滤；其余的可勾选并用**下载所选**进入同一个下载队列。
- 超过设定时间没有响应的应用会被标记为卡住，可以重试；列表可保存为 `.txt`。

## 5. 版本历史

- 输入 Bundle ID 或 App ID 后获取版本列表。
- 列表显示所有已发布的构建及其日期。
- 每行可单独下载，同样进入下载队列。

## 6. 购买记录

- 当前 Apple ID 拥有的全部应用，含 Bundle ID、App ID 和购买日期；登录后自动加载，点击**刷新**可重新获取。
- 可按系统筛选，并可打开带计数的**仅隐藏项**：被商店隐藏的应用往往只能在这里找到。
- 每行都有**下载**和**版本**。
- 列表可保存为 `.txt`，直接作为批量下载的输入。

## 7. 下载管理器

- 实时显示下载百分比、速度和状态。
- 按钮可直接打开已下载 `.ipa` 所在的文件夹。

## 8. 可暂停与继续的下载队列

- 单次下载、旧版本和批量任务中的每一项都进入同一个队列，并显示各自的位置。
- 每个文件可**暂停**、**继续**、**取消**，用 ↑/↓ 调整等待中的顺序，另有**全部暂停**和**全部继续**。
- 暂停不会丢失已下载的内容：ipatool 写入 `<名称>.ipa.tmp`，并从最后一个字节开始用范围请求继续。
- 由于 Apple 会限制并行传输，默认一次只下载一个文件。

## 9. IPA 资源库

- 独立标签页列出下载文件夹中的全部 `.ipa` 与 `.pkg`：名称、版本、最低系统、大小和日期均从包本身读取。
- 包的**账号**来自 `.ipa` 内的 `iTunesMetadata.plist`，因此重命名文件后依然正确，并以 👤 标记显示。
- 可按名称、日期、大小或版本排序，用 ↑/↓ 切换方向。
- 可按**账号**和**系统**（iOS/iPadOS、tvOS、macOS、其他）筛选，两者都只是隐藏行。
- 可多选后**安装所选**，或用**全部安装**把整个资源库加入队列。
- 单击即可安装，无需再次把文件上传到浏览器；删除前会确认。`.pkg`（macOS 应用）会列出，但不能装到 iPhone/iPad。

## 10. 安装到设备

- 通过 `libimobiledevice` 自动识别已连接的 iPhone/iPad，安装由 `ideviceinstaller` 完成。
- **安装队列：** 同一台设备一次只装一个包，多台设备并行。等待中的任务显示队列位置并可取消。
- **无线安装：** 同一 Wi-Fi 下的设备与 USB 设备一起显示，安装使用 `ideviceinstaller -n`，列表每五秒自动刷新。
- **配对会自动开始。** 插上数据线并解锁屏幕，iPhone 会自己弹出*要信任此电脑吗？*，点「信任」即可；卡片上的**配对**按钮只是没弹窗时的备用手段。
- **为什么 Wi-Fi 下看不到设备？** 标签页会说明可能的原因，诊断按钮会显示找到哪些工具、是否支持 `-n`、Bonjour 服务是否运行、`idevice_id -n` 返回了什么。Windows 上还会同时运行 `netmuxd`：它自己发现设备，其余请求转发给 Apple 的服务，因此 iTunes 照常工作。
- **可见性取决于供电。** 充电时即使锁屏手机通常也会应答；用电池时往往在锁屏那一刻消失，低电量模式下几乎立即消失。解锁或插上电源，几秒内就会回来。
- **设备卡片显示电量：** 🔋 加百分比，并标明正在充电还是用电池；从未应答过的设备没有这一行。
- **Apple TV / tvOS：** 电视没有 USB 接口，只能通过网络配对。在电视上打开「设置 → 遥控器与设备 → 遥控应用与设备」并保持该界面打开——上面会显示配对码。

  各系统的能力：

  | 系统 | 列表中的 Apple TV | 配对 | 安装 `.ipa` | tvOS 26.4+ |
  | --- | --- | --- | --- | --- |
  | Windows | 通过 Wi-Fi（`_apple-mobdev2`） | `idevicepair -w`，PIN 在命令行窗口 | `ideviceinstaller -n` | ❌ 需要装有 CoreDevice 的 Mac |
  | 没有 Xcode 的旧版 macOS | 通过 Wi-Fi（`_apple-mobdev2`） | `idevicepair -w`，PIN 在界面输入框 | `ideviceinstaller -n` | ❌ 需要装有 CoreDevice 的 Mac |
  | 装有 Xcode 15+ 的旧版 macOS | CoreDevice（`xcrun devicectl`） | `devicectl manage pair`（按 identifier），PIN 在界面 | `devicectl device install app` | ✅ |
  | 新版 macOS（26/27） | CoreDevice（`/usr/bin/devicectl`），无需 Xcode | `devicectl manage pair`（按 identifier），PIN 在界面 | `devicectl device install app` | ✅ |

  - **带 CoreDevice 的 macOS** — 在 macOS 26/27 上 CoreDevice 属于系统，无需 Xcode；更早的系统则随 Xcode 15+ 提供。电视会自动出现在列表里，并带有「Xcode」标记。点击**配对**，输入电视屏幕上的配对码：程序会自己在网络中寻找电视，并在输入配对码后确认它确实响应，因此不会出现假的「已配对」。
  - **没有 Xcode 的旧版 macOS 和 Windows：** 走传统方式——**配对**会执行 `idevicepair -w`，PIN 在输入框中输入（Windows 上在打开的命令行窗口中输入；`tools` 文件夹的现成命令显示在旁边）。这一方式适用于 **tvOS 26.4** 之前的电视：从 26.4 起 Apple 同时取消了传统配对和旧的安装协议——电视只通过 RemotePairing 广播自己，而只有 CoreDevice 支持它。tvOS 26.4 及更新的电视既无法从 Windows、也无法从旧版 macOS 配对，需要一台装有 CoreDevice 的 Mac。
  - **Apple TV 不需要 netmuxd。** 它用于在网络中查找 iPhone；电视通过 CoreDevice 或传统 PIN 方式配对。
  - 之后安装与 iPhone 相同：选择设备并点击**安装**。

## 11. 开发者模式

- 默认关闭，未开启时不记录任何内容，设置会被记住。
- 列出浏览器与服务器之间的每次交互：方法、路径、HTTP 状态、耗时和大小；点击行可查看请求与响应内容。
- 可按文本筛选、隐藏成功的请求、暂停记录，并把整份日志或选中项保存为文本文件。
- 日志只存在于浏览器标签页的内存中（最近 200 条），不会发送到任何地方。

## 12. 语言与主题

- 顶栏按钮在中文、英语、俄语、德语、西班牙语、日语、越南语和印地语之间切换；首次选择前界面跟随浏览器语言。
- 旁边的太阳/月亮按钮切换深色与浅色主题，选择同样会被记住。

---

Windows 疑难排查的最详细版本：[English](GUIDE.en.md) · [Русский](GUIDE.ru.md)
