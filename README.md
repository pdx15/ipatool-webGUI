[![GitHub Release](https://img.shields.io/github/release/pdx15/ipatool-webGUI)](https://github.com/pdx15/ipatool-webGUI/releases)
[![Github All Releases](https://img.shields.io/github/downloads/pdx15/ipatool-webGUI/total.svg)](https://github.com/pdx15/ipatool-webGUI/releases)
[![ViewCount](https://views.whatilearened.today/views/github/pdx15/ipatool-webGUI.svg)](https://github.com/pdx15/ipatool-webGUI)
[![Donations Page](https://github.com/andry81-cache/gh-content-static-cache/raw/master/common/badges/donate/donate.svg)](https://github.com/pdx15/ipatool-webGUI#%D0%B4%D0%BE%D0%BD%D0%B0%D1%82donate)

![EN](https://img.shields.io/badge/LOC:-EN-blue) ![RU](https://img.shields.io/badge/RU-blue) ![DE](https://img.shields.io/badge/DE-blue) ![VI](https://img.shields.io/badge/VI-blue) ![HI](https://img.shields.io/badge/HI-blue) ![ZH](https://img.shields.io/badge/ZH-blue) ![JA](https://img.shields.io/badge/JA-blue) ![ES](https://img.shields.io/badge/ES-blue)

# ipatool webGUI
Download for macOS/windows - https://github.com/pdx15/ipatool-webGUI/releases

DEMO MODE [pdx15.github.io](https://pdx15.github.io/ipatool-webGUI/)

A web-based GUI tool that searches, downloads, and installs App Store app
packages (`.ipa` files) for iOS, iPadOS, tvOS, watchOS, visionOS, and macOS.

![ipatool GUI preview](resources/social-preview.png)

This is an unofficial community project. It is not affiliated with Apple or the
upstream `ipatool` maintainers.

## Features

- **Search** the App Store and the bundled list of apps that were removed from
  it, with iPhone, iPad and Apple TV filters.
- **One-click download** of `.ipa` and `.pkg` packages, with readable file names
  such as `Pinterest_14.39_iOS16.0_spdx15.ipa`.
- **Mass check and download** from a text list, with apps your account does not
  own filtered out and the remaining list saved back to a file.
- **Download queue** with pause, resume, cancel and reordering — a paused
  transfer continues from where it stopped.
- **Purchase history** and **version history**: every app owned by the account
  and every older build of an app.
- **Local library** of every package in the download folder, with sorting,
  account and OS filters, multi-select, one-click install and deletion.
- **Install queue per device**: one package at a time on a phone, several
  devices in parallel.
- **Installs over the cable or over Wi-Fi**, including **Apple TV without a
  cable** — paired by the PIN shown on the TV.
- **Charge on the device card**, with a warning when a phone on the network is
  about to drop off.
- **Wi-Fi diagnostics** that name the reason a device is missing instead of
  showing an empty list.
- **Apple ID login** with two-factor support.
- **Developer mode** tab that records what the browser and the server exchange.
- **One library folder**, chosen once on the Library tab and remembered in
  `settings.json`: every download is saved there, so a package is in place for
  installation straight away. Without the file the default folder is used.
- **8 interface languages**, dark and light themes.

Step-by-step walkthroughs of every tab, in all eight interface languages:
[guides](guides/README.md) — English, Russian, German, Spanish, Japanese,
Vietnamese, Chinese and Hindi.

## Install

Every archive carries the web GUI, the Apple device tools it uses and the
libraries those tools need, so there is nothing to install on the machine: no
Homebrew, no distribution packages. Pick the archive for your system:

| System | Archive |
| --- | --- |
| macOS, Apple Silicon | `ipatool-<version>-arm64-macOS.tar.gz` |
| macOS, Intel | `ipatool-<version>-amd64-macOS.tar.gz` |
| Windows 10/11 x64 | `ipatool-<version>-windows.tar.gz` |
| Linux x86_64 | `ipatool-<version>-amd64-linux.tar.gz` |
| Linux arm64 (Raspberry Pi, ARM servers, ARM VMs) | `ipatool-<version>-arm64-linux.tar.gz` |

Unpack the archive and start the GUI from inside the unpacked folder, because the
program looks for `tools/` and keeps its library next to itself:

```shell
tar -xzf ipatool-<version>-arm64-macOS.tar.gz
cd ipatool-<version>-arm64-macOS
./ipatool gui
```

### macOS

macOS marks downloaded files with the quarantine attribute and then refuses to
start them. Clear it once, and the bundled tools run without Homebrew:

```shell
xattr -dr com.apple.quarantine .
./ipatool gui
```

### Linux

The Linux archive is self-contained: `idevice_id`, `ideviceinfo`,
`ideviceinstaller`, `idevicepair`, `usbmuxd` and `netmuxd` are inside `tools/`
together with `tools/lib`, where their own copies of libimobiledevice, libusb,
libudev and libcurl live. It needs glibc 2.31 or newer — that is Debian 11,
Ubuntu 20.04, RHEL 9, Fedora and anything newer, including their ARM builds.

```shell
tar -xzf ipatool-<version>-amd64-linux.tar.gz
cd ipatool-<version>-amd64-linux
./ipatool-gui.sh
```

Two things cannot live inside an archive, because they write to `/etc` and need
administrator rights: the udev rule that lets your desktop session open the
cable-connected device, and the mux service that talks to it. The GUI therefore
checks them on start and offers the **Enable USB access** button; it asks for the
administrator password once, installs the rule and starts the bundled `usbmuxd`
as a systemd unit. Without systemd the daemon is started directly.

If you prefer a terminal, the same steps are:

```shell
sudo install -D -m 0644 tools/udev/39-usbmuxd.rules /etc/udev/rules.d/39-usbmuxd.rules
sudo udevadm control --reload-rules && sudo udevadm trigger
./ipatool-gui.sh
```

No distribution package is required at any point. A distribution `usbmuxd`, if it
is already running, is reused as is.

### Windows

A Windows build ships as `ipatool.exe`. Double-click `ipatool-gui.bat` (or run
`ipatool.exe gui`) and the interface opens in your default browser. See
the [guides](guides/README.md) for a detailed walkthrough in your language.

## Requirements and limitations

- App Store authentication in this build requires macOS with cgo enabled.
- Release binaries are provided for Apple Silicon and Intel Macs, Windows x64,
  and Linux on x86_64 and arm64.
- Two features stay macOS-only because they are Apple components and not part of
  this program: CoreDevice pairing with an Apple TV on tvOS 26.4 or newer needs
  the Apple Devices package, and iCloud sign-in needs iCloud for Windows.
- On Linux the App Store session is kept in a file inside the program folder,
  not in a system keychain: only some desktops provide a Secret Service, and a
  file works the same everywhere.
- The App Store protocol is private and can change without notice.
- Downloaded App Store packages remain encrypted and are tied to the Apple ID
  that acquired them.
- You are responsible for following Apple's terms and applicable law.

## Credits and license

Based on [`majd/ipatool`](https://github.com/majd/ipatool) and distributed under the [MIT License](LICENSE). The original copyright and
license notice are preserved.

## Донат/Donate

Если вы хотите оставить чаевые, то можно это сделать по ссылке ниже или через QR-код:

[![Поддержать через CloudTips](resources/qrCode.png)](https://pay.cloudtips.ru/p/1569852d)

**Оставить чаевые через CloudTips:** https://pay.cloudtips.ru/p/1569852d

| Crypto Currency | Network | Wallet ID |
|--------------|------|----------------|
| **USDT**     | TRC20 | `TGm951N5TpuBKayeAP6vL8wAdB9vEvdMyo` |
| **USDT**     | ERC20 | `0xd938130bce0C9A6a8F83dDe4fEAF6A86847c148B` |
| **BTC**      |    | `c1qhg00wd03fnhdpwhg8fa4a3tpshhmsf0uslw8nf` |
