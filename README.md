[![GitHub Release](https://img.shields.io/github/release/pdx15/ipatool-webGUI)](https://github.com/pdx15/ipatool-webGUI/releases)
[![Github All Releases](https://img.shields.io/github/downloads/pdx15/ipatool-webGUI/total.svg)](https://github.com/pdx15/ipatool-webGUI/releases)
[![ViewCount](https://views.whatilearened.today/views/github/pdx15/ipatool-webGUI.svg)](https://github.com/pdx15/ipatool-webGUI)
[![Donations Page](https://github.com/andry81-cache/gh-content-static-cache/raw/master/common/badges/donate/donate.svg)](https://github.com/pdx15/ipatool-webGUI#%D0%B4%D0%BE%D0%BD%D0%B0%D1%82donate)

![EN](https://img.shields.io/badge/LOC:-EN-blue) ![RU](https://img.shields.io/badge/RU-blue) ![DE](https://img.shields.io/badge/DE-blue) ![VI](https://img.shields.io/badge/VI-blue) ![HI](https://img.shields.io/badge/HI-blue) ![ZH](https://img.shields.io/badge/ZH-blue) ![JA](https://img.shields.io/badge/JA-blue) ![ES](https://img.shields.io/badge/ES-blue)

# ipatool webGUI
Download for macOS/Windows/Linux - https://github.com/pdx15/ipatool-webGUI/releases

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

1. Download the `.tar.gz` archive for your system from [Releases](https://github.com/pdx15/ipatool-webGUI/releases) and extract it.
2. Start the program from the extracted folder:
   - **Windows:** double-click `ipatool-gui.bat`.
   - **macOS:** open Terminal in the folder, clear the quarantine attribute, then run:
     ```shell
     xattr -dr com.apple.quarantine .
     ./ipatool gui
     ```
   - **Linux:** run `./ipatool-gui.sh`.
3. See the [guides](guides/README.md) for system-specific steps and requirements.

## Requirements and limitations

- App Store authentication in this build requires macOS with cgo enabled.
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
