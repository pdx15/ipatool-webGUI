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

- **App search** across the official App Store **and** a bundled catalog of apps
  that were removed from the App Store but can still be downloaded by their App
  ID (`Apps_ID_List.txt`, compiled into the binary). The two result groups are
  shown separately, with the removed apps listed first (`/api/search/all`
  answers with both groups in that order, best matches on top).
- **One-click download** of encrypted `.ipa` packages tied to your Apple ID. When
  the GUI chooses the filename, it reads the app name, marketing version, minimum
  OS and platform from the downloaded IPA, then appends the Apple ID name before
  `@` (for example `Pinterest_14.39_iOS16.0_spdx15.ipa`).
- **Mass check & download** from a `.txt` list (`Name: AppID` format). Apps your
  account never owned are filtered out, and the remaining list can be saved back
  to a text file.
- **Download queue with pause and resume.** Every download — a single app, an
  older version or an item of a mass dump — is queued and shown in one list on
  the Downloads tab: place in the queue, per-file controls, "pause all" and
  "resume all". Pausing stops the transfer without losing what was already
  downloaded: ipatool keeps writing into `<file>.ipa.tmp`, and resuming sends a
  range request from the byte it stopped at, so a 4 GB game is not downloaded
  twice. One download runs at a time by default (Apple throttles parallel Store
  transfers); `IPATOOL_GUI_DOWNLOAD_CONCURRENCY` raises that to at most 4.
- **Local library tab** with every `.ipa`/`.pkg` of the download folder: name,
  version, minimum OS, size, date and the **Apple ID that bought the package**
  read from `iTunesMetadata.plist` inside the `.ipa` (a package without it falls
  back to the account suffix of the file name and is flagged as such), sorting
  by name, date, size or version, **filters by account and by OS**, checkboxes
  with "install selected"/"install all", one-click install to the selected device and file
  removal. Installing from the library does not upload the package to the
  browser again and does not delete it afterwards.
- **Install queue:** every install — an upload from the install tab, a single
  library package or a whole batch of them — goes through a per-device queue, so
  one iPhone installs strictly one package at a time while two devices work in
  parallel. Waiting jobs show their place in line and can be cancelled, which
  either drops them from the queue or kills the running `ideviceinstaller`.
- **Wi-Fi troubleshooting:** the install tab refreshes the device list by itself
  and, when no network device is listed, names the reason and runs a built-in
  diagnostic (`idevice_id -n` support, mDNS/Bonjour responder, raw tool output,
  pairing state) instead of silently showing nothing.
- **netmuxd shim (Windows, optional):** iPhones on recent iOS advertise
  themselves in a form Apple's service ignores, so they never reach
  `idevice_id`. The Windows archive bundles [netmuxd](https://github.com/jkcoxson/netmuxd)
  (LGPL-2.1, licence next to the binary) and can start it in shim mode from the
  diagnostic panel: it discovers those devices itself and forwards everything
  else to Apple's service on `127.0.0.1:27015`, so iTunes keeps working. Only the
  tool processes the GUI spawns get `USBMUXD_SOCKET_ADDRESS` pointing at it, and
  it is stopped when the window closes. macOS needs nothing extra — its system
  usbmuxd and Bonjour already list network devices.
- **The Wi-Fi setup in four steps** sits right on the install tab (cable → tap
  «Доверять» on the phone, because pairing starts by itself as soon as the device
  is listed → «Wi-Fi-синхронизация» → unplug). The Pair button is named as the
  fallback for the case where the prompt never appeared, so the diagnostic panel
  is only needed when something actually goes wrong.
- **The netmuxd shim starts with the GUI** on Windows and stops with it; set
  `IPATOOL_NO_NETMUXD=1` to keep it down, and the diagnostic panel still has the
  manual start/stop buttons.
- **Pairing over the cable:** the trust prompt appears on the phone by itself once
  it is connected and unlocked — the tools ask for it as soon as they probe the
  device — and the GUI only has to follow along. An unpaired phone still offers the
  pairing step right on its card, USB or Wi-Fi, as the fallback; after a successful
  pairing a running netmuxd is
  restarted, because it reads the pairing records when it starts and a phone
  paired a second ago is otherwise still unknown to it.
- **Charge and charger on the device card:** the phone's own
  `com.apple.mobile.battery` values show as «🔋 82 % · на зарядке», and a network
  device that is on battery below 20 % gets a warning, because Low Power Mode is
  what usually takes it off Wi-Fi mid-install.
- **Wi-Fi syncing switch without iTunes:** the phone's own
  `com.apple.mobile.wireless_lockdown/EnableWifiConnections` value — the one
  iTunes' "Sync with this iPhone over Wi-Fi" box sets — can be read and flipped
  from the device card (plain lockdown over usbmuxd, so the phone must be
  connected and paired). Apple's mux service hands a phone to the tools over the
  network only once that value is on. The panel stays open while the device list
  refreshes every five seconds — it has its own close button and also closes on a
  second click on the card's Wi-Fi button.
- **Version history** for downloading older builds of an app.
- **Install to device** through `libimobiledevice` (`ideviceinstaller`), by cable
  or **over Wi-Fi** (`ideviceinstaller -n`). Devices found on the local network
  are listed next to the USB ones, so the iPhone/iPad can stay unplugged once
  Wi-Fi sync is enabled.
- **Apple TV (tvOS) support without a cable** — the Apple TV has no USB port, so
  it is paired from the GUI with the PIN it shows on screen (`idevicepair -w`,
  Settings → Remotes and Devices → Remote App and Devices) and installed over
  the network. On Windows the PIN is typed into a console window that the
  pairing button opens with the command already running, because `idevicepair`
  reads it with `getch()` and a pipe cannot feed it. All device tools,
  `idevicepair` included, ship in the release archive.
- Built-in **Apple ID login** with 2FA support.
- The GUI automatically creates and reuses ipatool's local keychain passphrase,
  so file-backed storage does not prompt in the terminal. The passphrase stays
  in the per-user ipatool state directory and is never sent to Apple or the
  browser; its at-rest protection relies on the operating system's file
  permissions. A file-backed session encrypted earlier with a different,
  manually entered passphrase may need one new Apple ID login.
- **Developer mode** tab (off by default) that logs the browser/server
  exchange like a network panel: method, path, status, response time and
  body size, with a click-through preview of the response body. The log is
  kept in memory only and can be saved to a text file (whole log or a single
  entry) from the tab.
- Multilanguage interface (English, Russian, German, Spanish, Japanese,
  Vietnamese, Hindi, Chinese) with a language drop-down in the header, dark and
  light themes.

## Install

Download the release archive, extract it, and grant execute permissions:

```shell
chmod +x ipatool-webGUI-arm64-macOS
xattr -d com.apple.quarantine ipatool-webGUI-arm64-macOS
```

Run the GUI:

```shell
./ipatool-webGUI-arm64-macOS gui
```

If you want to install it as the `ipatool` command:

```shell
sudo install -m 0755 ipatool-webGUI-arm64-macOS /usr/local/bin/ipatool
ipatool gui
ipatool --version
```

### Windows

A Windows build ships as `ipatool.exe`. Double-click `ipatool-gui.bat` (or run
`ipatool.exe gui`) and the interface opens in your default browser. See
[WINDOWS_GUI_GUIDE.md](WINDOWS_GUI_GUIDE.md) (English) or
[ИНСТРУКЦИЯ_GUI.md](ИНСТРУКЦИЯ_GUI.md) (Russian) for a detailed walkthrough.

## Requirements and limitations

- App Store authentication in this build requires macOS with cgo enabled.
- Release binaries are provided for Apple Silicon and Intel Macs.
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
