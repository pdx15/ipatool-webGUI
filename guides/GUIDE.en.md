# 🖥️ ipatool GUI Guide (Windows, macOS, Linux)

🌍 Other languages: [guides index](README.md)

The graphical user interface (GUI) for **ipatool** enables any user without technical or command-line skills to effortlessly search, license, and download iOS/iPadOS `.ipa` packages directly from the Apple App Store on Windows, macOS or Linux.

---

## 🚀 1-Click Launch

1. **Extract the archive** to any folder on your computer.
2. **Double-click:**
   - **`ipatool-gui.bat`** (or **`ipatool.exe`**).
3. The modern GUI opens automatically in your browser or desktop application window.

## 🍎🐧 Running on macOS and Linux

The archive already contains everything the program needs: the Apple tools, `usbmuxd` and their libraries. No Homebrew and no distribution packages are required.

1. **Download the archive for your system:** `…-arm64-macOS.tar.gz`, `…-amd64-macOS.tar.gz`, `…-amd64-linux.tar.gz` (x86_64) or `…-arm64-linux.tar.gz` (ARM: Raspberry Pi, ARM servers, ARM virtual machines).
2. **Unpack it and start the program from inside the folder:** `./ipatool-gui.sh` — it looks for `tools/` next to itself.
3. **macOS:** clear the quarantine attribute once: `xattr -dr com.apple.quarantine .`
4. **Linux:** on the first start press **Enable USB access** — the program asks for the administrator password once, installs the udev rule and starts the bundled `usbmuxd`. Without it the computer sees no iPhone over the cable: this is the only step that cannot live inside the archive, because it writes to `/etc`.

> The Linux build needs glibc 2.31 or newer — that is Debian 11, Ubuntu 20.04, RHEL 9, Fedora and anything newer, including their ARM builds.

### Download archive and platform-specific requirements

All release downloads are `.tar.gz` archives. Choose the one matching your system:

| System | Archive |
| --- | --- |
| macOS, Apple Silicon | `ipatool-<version>-arm64-macOS.tar.gz` |
| macOS, Intel | `ipatool-<version>-amd64-macOS.tar.gz` |
| Windows 10/11 x64 | `ipatool-<version>-windows.tar.gz` |
| Linux x86_64 | `ipatool-<version>-amd64-linux.tar.gz` |
| Linux arm64 (Raspberry Pi, ARM servers, ARM VMs) | `ipatool-<version>-arm64-linux.tar.gz` |

The Linux archive includes `idevice_id`, `ideviceinfo`, `ideviceinstaller`,
`idevicepair`, `usbmuxd`, `netmuxd` and their dependencies under `tools/lib`,
including libimobiledevice, libusb, libudev and libcurl. No Homebrew or
distribution packages are needed. The **Enable USB access** button uses
`pkexec` to install the udev rule and start the bundled `usbmuxd` with
administrator permission (as a systemd unit when available, directly otherwise).
An already-running distribution `usbmuxd` is reused.

Some Apple components are not bundled:

- **Apple TV on tvOS 26.4 or newer:** pairing uses CoreDevice, which is available
  only on macOS and requires the Apple Devices package.
- **iCloud sign-in on Windows:** requires iCloud for Windows to be installed.
- **Linux session storage:** the App Store session is kept in a file inside the
  program folder rather than a system keychain. Secret Service is not available
  on every Linux desktop, while the file-based storage works across desktops.

---

## 🌟 Key Features

1. **Apple ID Authentication with 2FA Support:**
   - Simple visual login dialog.
   - Interactive modal prompt for 6-digit two-factor verification codes.
   - Safe and direct communication with Apple servers over SRP-6a / GSA protocol.
   - The GUI automatically creates and reuses ipatool's local keychain passphrase, so no terminal prompt is needed; this is separate from your Apple ID password. An existing session encrypted with a different, manually entered passphrase may require one new Apple ID login.

2. **App Store Search & Discovery:**
   - Search by app name or paste an App Store URL.
   - Filter by iPhone, iPad, or Apple TV.
   - View app icons, prices, versions, and bundle IDs.
   - 1-click Download, 1-click License acquisition, and Version history.

3. **Direct Download:**
   - Download by Bundle Identifier or numeric App ID.
   - Optional version ID targeting.
   - Automatic free license acquisition (`--purchase`).

4. **Mass Check & Download:**
   - Paste a list or pick a `.txt` file where every line is a name and a numeric
     App ID (`1Password 7: 568903335`); App Store links are understood too.
   - Choose the platform and whether licences should be acquired automatically,
     then press **Check with Apple ID**: every ID is checked through Direct
     Download, so the result shows what can really be downloaded. Packages are
     saved into the library folder shown next to the field; that folder is
     changed on the Library tab.
   - Apps that this account does not own are listed separately as filtered out;
     the rest can be ticked (**Select all** / **Select none**) and downloaded
     with **Download selected**, through the same download queue.
   - An app that stops answering longer than the configured limit is marked as
     stuck and can be retried with **Retry failed**. The remaining list can be
     saved back to a `.txt` file.

5. **Version History & Archive Downloader:**
   - Look up all historic version IDs from Apple servers.
   - Download any previously released build with one click.

6. **Purchase History:**
   - Every app owned by the active Apple ID, with its Bundle ID, App ID and
     purchase date. The list is fetched once after sign-in and refreshed with
     **Refresh** (the request to Apple takes a while).
   - Filter by OS and switch on **hidden only** with its counter - apps hidden
     from the App Store are often found here and nowhere else.
   - Each row has **Download**, which goes through the download queue, and
     **Versions** for the version history of that app.
   - **Save list (.txt)** exports the history, which makes a ready-made input
     for mass download.

7. **Download Manager & Windows Explorer Integration:**
   - Live download percentage, speed, and status.
   - "Show in Explorer" button opens the downloaded `.ipa` location immediately.
   - Automatically named files use the app name, version, minimum OS and Apple ID name before `@` from the downloaded IPA/session (for example `Pinterest_14.39_iOS16.0_spdx15.ipa`). A filename entered explicitly is preserved.

8. **Download Queue with Pause & Resume:**
   - Every download — a single app, an older version or an item of a mass dump — is queued and listed in one place with its place in the queue.
   - Per-file **Pause / Resume / Cancel** and ↑/↓ to reorder the waiting files, plus **Pause all** and **Resume all**.
   - Pausing keeps what was already downloaded: ipatool writes into `<name>.ipa.tmp` and resumes with a range request from the last byte, so a large game is not downloaded again from zero.
   - One download runs at a time by default because Apple throttles parallel Store transfers; `IPATOOL_GUI_DOWNLOAD_CONCURRENCY=2` (up to 4) raises the limit.

9. **Local `.IPA` Library:**
   - A dedicated tab lists every `.ipa`/`.pkg` of the download folder with the app name, version, minimum OS, size and date read from the package itself.
   - The **account** of a package comes from `iTunesMetadata.plist` inside the `.ipa` (the `apple-id` ipatool writes when downloading), so it stays correct after a rename; a package without that file falls back to the account suffix of its name and says so. Each row shows the account as a 👤 badge.
   - Sort by name, date, size or version; the direction is toggled with ↑/↓ and remembered between launches.
   - Filter by **account** (including "no account") and by **OS** (iOS/iPadOS, tvOS, macOS, other) next to the sort select. Both filters only hide rows; the summary says how many of the packages are shown, and the filters are remembered between launches.
   - **Multi-select:** tick the packages (or use "Select all") and press **Install selected**, or press **Install all** to queue the whole library — handy after a mass dump.
   - **One-click install** to the selected device: the package is already on disk, so nothing is uploaded to the browser again and the file is kept after the install.
   - Remove a package from the folder with confirmation. A `.pkg` (a macOS app) is listed but cannot be installed on an iPhone/iPad.

10. **Install `.IPA` on a connected iOS device:**
   - Automatically detects connected iPhone/iPad devices with `libimobiledevice`.
   - Upload (or reuse) a downloaded `.IPA` and install it with `ideviceinstaller`.
   - **Install queue:** every install goes through a per-device queue, so one device installs one package at a time (two parallel `ideviceinstaller` runs collide in `lockdownd`) while different devices work in parallel. Waiting installs show their place in line and can be cancelled — a waiting one leaves the queue, a running one has its process killed.
   - **Wireless install:** devices on the same Wi-Fi network are listed next to
     the USB ones (enable Wi-Fi sync on the iPhone/iPad once and it can stay
     unplugged). The install then runs with `ideviceinstaller -n`. The list
     refreshes itself every five seconds while the tab is open.
   - **When no Wi-Fi device shows up**, the tab says why it could be (a build of
     `idevice_id` without `-n`, or the raw error from the tool) and the
     **"Why is my device not listed over Wi-Fi?"** button opens the diagnostics:
     which tools were found, whether they support `-n`, whether the mDNS/
     Bonjour service is running (it comes with iTunes on Windows), what
     `idevice_id -n` answered and whether this PC is paired with the device over
     Wi-Fi, plus the steps to try on this system.
   - **Wi-Fi discovery on Windows: netmuxd in front, Apple's service behind it.**
     The GUI starts the bundled `netmuxd` together with the window. It does its own
     mDNS discovery of `_apple-mobdev2._tcp` (it needs no Bonjour) and forwards
     everything else to `Apple Mobile Device Service` on `127.0.0.1:27015`; only the
     tool processes the GUI spawns get `USBMUXD_SOCKET_ADDRESS` pointing at it, so
     iTunes keeps working as before. `idevice_id -n` therefore sees whatever
     netmuxd found, and `libimobiledevice` having no mDNS code of its own is normal,
     not broken. If a phone resolves (`dns-sd -L` gives `iPhone-Name.local.:32498`)
     but `idevice_id -n` stays empty, check that netmuxd is running in the
     diagnostics panel. Without it the list depends on AMDS and Bonjour - that is
     the case where restarting **Apple Mobile Device Service** helps.
     Plain `idevice_id -l` hides network devices by design, so the diagnostics
     ask for `-l -n`.
   - **Pairing starts by itself.** Connect the cable and unlock the screen: the
     phone asks *Trust This Computer?* on its own, because the device is probed as
     soon as it appears in the list. Tap **Trust** there — the **Pair** button on
     the card is only the fallback for a prompt that never showed up (a locked
     screen, a phone that was plugged in while the list was busy).
   - **A phone can drop off Wi-Fi by itself.** Visibility follows power, not the
     lock screen: on a charger the phone usually keeps answering even with the
     screen locked, while on battery it often leaves the list once the screen
     locks — and in Low Power Mode almost immediately, because auto-lock drops to
     30 seconds. Unlock it or plug it in and it is back within seconds; the
     install then continues with `ideviceinstaller -n` as usual. If a phone that
     is unlocked and on a charger stays invisible, restart **Apple Mobile Device
     Service** (`services.msc`, or
     `net stop "Apple Mobile Device Service" && net start "Apple Mobile Device
     Service"` from an administrator prompt) - this is the usual fix, and the
     install then works with `ideviceinstaller -n` as usual. The diagnostics panel
     has a **Restart Apple's service** button for exactly this: it asks Windows for
     administrator rights once, stops and starts the service, and refreshes the
     device list; the manual command is shown as a hint underneath.
   - **Several phones:** every device is paired and Wi-Fi-enabled on its own, so a
     pairing record for one phone never blocks another (records are per-UDID files
     in `C:\ProgramData\Apple\Lockdown`). A second phone shows up once it has the
     same checkbox applied on this computer and its screen is unlocked; the
     diagnostics list every `_apple-mobdev2._tcp` instance it hears and mark each
     one as **classic (Wi-Fi sync)** or **RemotePairing**: iOS 17+ devices publish a
     `-supportsRP-<n>` variant for Remote Pairing, and Apple's service only connects
     to the classic form, so a phone that shows up only as RemotePairing needs the
     checkbox applied before it can be installed to. `idevicepair hostid`
     changes only if the Windows installation is cloned or reinstalled - that is
     the one case where all pairings break at once and every device must be paired
     again.
   - **The card shows the charge.** Each device lists «🔋 82 % · on a charger» /
     «on battery», read from the phone's `com.apple.mobile.battery` domain in the
     same probe that reads its name; a phone that never answered simply has no
     battery line.
   - **Wi-Fi visibility depends on power.** On a charger the phone usually keeps
     answering with the screen locked; on battery it usually drops off the network
     once the screen locks (it can vanish within ~15 seconds), and the network
     install aborts - the device card says so as well. In Low Power Mode the drop
     comes almost immediately, because auto-lock is shortened to 30 seconds. This
     is also why Apple's own Wi-Fi sync is written to run while the device is
     charging: a phone on a cable stays reachable far more reliably than one
     running on battery.
   - **Apple TV / tvOS:** the TV has no USB port, so it is paired over the network. On the TV open Settings → Remotes and Devices → Remote App and Devices and leave that screen open - the code appears on it.

     What each system can do:

     | System | Apple TV in the list | Pairing | Installing `.ipa` | tvOS 26.4+ |
     | --- | --- | --- | --- | --- |
     | Windows | over Wi-Fi (`_apple-mobdev2`) | `idevicepair -w`, PIN in the console window | `ideviceinstaller -n` | ❌ needs a Mac with CoreDevice |
     | Older macOS without Xcode | over Wi-Fi (`_apple-mobdev2`) | `idevicepair -w`, PIN in the GUI field | `ideviceinstaller -n` | ❌ needs a Mac with CoreDevice |
     | Older macOS with Xcode 15+ | CoreDevice (`xcrun devicectl`) | `devicectl manage pair` by identifier, PIN in the GUI | `devicectl device install app` | ✅ |
     | Newer macOS (26/27) | CoreDevice (`/usr/bin/devicectl`), no Xcode needed | `devicectl manage pair` by identifier, PIN in the GUI | `devicectl device install app` | ✅ |

     - **macOS with CoreDevice** — on macOS 26/27 CoreDevice is part of the system and Xcode is not needed; on older macOS it comes with Xcode 15+. The TV appears in the list on its own, with an "Xcode" badge. Press **Pair** and enter the code shown on the TV: the app finds the box on the network by itself and, once the code is in, checks that the box actually answers — so a false "Paired" cannot happen.
     - **Older macOS without Xcode, and Windows:** this is the classic route — **Pair** runs `idevicepair -w`, and the PIN goes into the input field (on Windows, into the console window that opens; the ready-made command for the `tools` folder is shown next to it). It works on TVs up to **tvOS 26.4**: from 26.4 on, Apple dropped both the classic pairing and the old install protocol, so the TV announces itself over RemotePairing only, and only CoreDevice speaks that. A TV on tvOS 26.4 or newer pairs with neither Windows nor an older macOS - that needs a Mac with CoreDevice.
     - **netmuxd is not needed for an Apple TV.** It finds iPhones on the network; the TV is paired either by CoreDevice or by the classic PIN route.
     - After that the install works like on an iPhone: pick the device and press **Install**.

11. **Developer Mode (server response log):**
   - Disabled by default; nothing is recorded until you switch it on, and the
     preference is remembered between launches.
   - Lists every browser/server exchange: method, path, HTTP status, response
     time and body size. Click a row to read the request and response bodies.
   - Filter by text, hide successful calls, pause the recording, or save the
     whole log / the selected entry to a text file.
   - The log lives in the browser tab's memory only (last 200 calls) and is
     never uploaded anywhere.

12. **Language and Theme:**
   - The button in the header switches between English, Russian, German,
     Spanish, Japanese, Vietnamese, Hindi and Chinese; the choice is remembered,
     and until one is made the interface follows the browser language.
   - The sun/moon button next to it switches the dark and light themes, and that
     choice is remembered between launches.
