# 🖥️ ipatool GUI – Handbuch (Deutsch)

🌍 Andere Sprachen: [Übersicht der Handbücher](README.md)

Die grafische Oberfläche (GUI) für **ipatool** erlaubt es, ganz ohne Kommandozeile `.ipa`-Pakete aus dem Apple App Store zu suchen, zu lizenzieren und herunterzuladen – und sie auf iPhone, iPad oder Apple TV zu installieren.

---

## 🚀 Schnellstart

1. **Archiv entpacken** – in einen beliebigen Ordner.
2. **Doppelklick auf `ipatool-gui.bat`** (oder `ipatool.exe`).
3. Die Oberfläche öffnet sich im Browser.

## 🍎🐧 Start unter macOS und Linux

Das Archiv enthält bereits alles, was das Programm braucht: die Apple-Werkzeuge, `usbmuxd` und deren Bibliotheken. Homebrew oder Distributionspakete sind nicht nötig.

1. **Laden Sie das Archiv für Ihr System:** `…-arm64-macOS.tar.gz`, `…-amd64-macOS.tar.gz`, `…-amd64-linux.tar.gz` (x86_64) oder `…-arm64-linux.tar.gz` (ARM: Raspberry Pi, ARM-Server, ARM-VMs).
2. **Entpacken und aus dem Ordner heraus starten:** `./ipatool-gui.sh` — das Programm sucht `tools/` neben sich.
3. **macOS:** einmal das Quarantäne-Attribut entfernen: `xattr -dr com.apple.quarantine .`
4. **Linux:** beim ersten Start **„USB-Zugriff aktivieren“** drücken — das Programm fragt einmal nach dem Administratorkennwort, installiert die udev-Regel und startet das mitgelieferte `usbmuxd`. Ohne diesen Schritt sieht der Rechner kein iPhone über das Kabel: das ist der einzige Teil, der nicht im Archiv liegen kann, weil er nach `/etc` schreibt.

> Der Linux-Build braucht glibc 2.31 oder neuer — also Debian 11, Ubuntu 20.04, RHEL 9, Fedora und alles Neuere, auch als ARM-Build.

---

## 1. Apple-ID-Konto

- E-Mail-Adresse und Passwort eingeben; der sechsstellige Code der Zwei-Faktor-Authentifizierung wird in einem eigenen Fenster abgefragt.
- Die Passphrase für den lokalen Schlüsselbund erzeugt die GUI selbst – ein Terminal wird dafür nicht gebraucht. Sie ist nicht Ihr Apple-ID-Passwort.
- Nach dem Anmelden lädt die GUI den Kaufverlauf des Kontos; die Sitzung bleibt für den nächsten Start erhalten.

## 2. App-Suche

- Im Suchfeld: Name, Bundle-ID oder App-Store-Link (`https://apps.apple.com/app/id…`).
- Filter für iPhone, iPad und Apple TV.
- Jede Zeile zeigt Symbol, Preis, Version und Bundle-ID und bietet **Herunterladen**, Lizenzerwerb und **Versionen**.
- Neben den aktuellen Apps erscheint auch der mitgelieferte Katalog der aus dem App Store entfernten Apps.

## 3. Direkter Download

- Bundle-ID oder numerische App ID eingeben und den Download starten.
- Optional eine bestimmte Versions-ID angeben, um eine ältere Build zu laden.
- Das Paket landet im Bibliotheksordner, der im Feld steht; die Lizenz wird automatisch erworben.
- Ohne eigenen Dateinamen heißt die Datei nach App, Version, Mindest-OS und Kontonamen, z. B. `Pinterest_14.39_iOS16.0_spdx15.ipa`.

## 4. Massen-Download

- Liste einfügen oder eine `.txt`-Datei wählen: jede Zeile enthält Name und numerische App ID (`1Password 7: 568903335`); App-Store-Links werden ebenfalls verstanden.
- Plattform und automatischen Lizenzerwerb einstellen und **Mit Apple-ID prüfen** drücken: jede ID läuft durch den direkten Download, das Ergebnis zeigt also, was wirklich ladbar ist. Gespeichert wird im Bibliotheksordner aus dem Feld — änderbar im Tab „Bibliothek“.
- Apps, die dieses Konto nicht besitzt, stehen getrennt als herausgefiltert; der Rest lässt sich markieren und mit **Ausgewählte laden** in die Download-Warteschlange geben.
- Eine App, die länger als die eingestellte Zeit nicht antwortet, gilt als hängend und kann mit **Wiederholen** erneut versucht werden; die Liste lässt sich als `.txt` speichern.

## 5. Versionsverlauf

- Bundle-ID oder App ID eingeben und **Versionen** abrufen.
- Die Liste zeigt alle jemals veröffentlichten Builds mit Datum und Versionsnummer.
- Jede Zeile lässt sich einzeln herunterladen – der Download läuft über dieselbe Warteschlange.

## 6. Kaufverlauf

- Alle Apps des aktiven Apple ID-Kontos mit Bundle-ID, App ID und Kaufdatum; die Liste wird nach dem Anmelden geladen und mit **Aktualisieren** neu geholt.
- Filter nach OS und die Option **Nur versteckte** mit Zähler: aus dem Store ausgeblendete Apps finden sich oft nur hier.
- Jede Zeile bietet **Herunterladen** und **Versionen**.
- Die Liste lässt sich als `.txt` speichern und direkt als Eingabe für den Massen-Download verwenden.

## 7. Download-Manager

- Fortschritt in Prozent, Geschwindigkeit und Status während des Downloads.
- Eine Schaltfläche öffnet den Ordner mit der fertigen `.ipa`-Datei.

## 8. Warteschlange mit Pause und Fortsetzen

- Jeder Download – einzelne App, alte Version oder Massen-Dump – landet in einer Warteschlange und zeigt dort seinen Platz.
- Pro Datei **Pause**, **Fortsetzen**, **Abbrechen** sowie ↑/↓ zum Umsortieren der wartenden Dateien, dazu **Alle pausieren** und **Alle fortsetzen**.
- Pausieren verwirft nichts: ipatool schreibt in `<name>.ipa.tmp` und setzt mit einer Bereichsanfrage ab dem letzten Byte fort.
- Standardmäßig läuft ein Download gleichzeitig, weil Apple parallele Store-Transfers bremst.

## 9. Lokale IPA-Bibliothek

- Eigene Registerkarte mit allen `.ipa`- und `.pkg`-Dateien des Download-Ordners: Name, Version, Mindest-OS, Größe und Datum stammen aus dem Paket selbst.
- Das **Konto** eines Pakets wird aus der `iTunesMetadata.plist` im `.ipa` gelesen und bleibt daher auch nach dem Umbenennen richtig; es erscheint als 👤-Abzeichen.
- Sortierung nach Name, Datum, Größe oder Version, Richtung mit ↑/↓ umschaltbar.
- Filter nach **Konto** und nach **OS** (iOS/iPadOS, tvOS, macOS, sonstige) – beide blenden nur aus.
- Mehrfachauswahl und **Ausgewählte installieren**, oder **Alle installieren** für die ganze Bibliothek.
- Installieren mit einem Klick, ohne die Datei erneut in den Browser zu laden; Löschen nur nach Rückfrage. `.pkg` (macOS-Apps) werden gelistet, lassen sich aber nicht auf iPhone/iPad installieren.

## 10. Installation auf einem Gerät

- Angeschlossene iPhone/iPad-Geräte werden mit `libimobiledevice` automatisch erkannt; die Installation übernimmt `ideviceinstaller`.
- **Installationswarteschlange:** pro Gerät wird ein Paket nach dem anderen installiert, verschiedene Geräte laufen parallel. Wartende Installationen zeigen ihren Platz und lassen sich abbrechen.
- **Kabellos:** Geräte im selben WLAN erscheinen neben den USB-Geräten; die Installation läuft dann mit `ideviceinstaller -n`. Die Liste aktualisiert sich alle fünf Sekunden.
- **Kopplung startet von selbst.** Kabel anschließen und den Bildschirm entsperren: das iPhone fragt von sich aus *Diesem Computer vertrauen?*. Antippen – die Schaltfläche **Koppeln** ist nur der Notausgang, wenn die Abfrage ausgeblieben ist.
- **Warum ist kein Gerät im WLAN zu sehen?** Die Registerkarte nennt den Grund, und die Schaltfläche für die Diagnose zeigt, welche Werkzeuge gefunden wurden, ob sie `-n` unterstützen, ob der Bonjour-Dienst läuft und was `idevice_id -n` geantwortet hat. Unter Windows läuft dabei `netmuxd` mit: es findet die Geräte selbst und leitet alles andere an den Dienst von Apple weiter, sodass iTunes unverändert funktioniert.
- **Die Reichweite hängt vom Strom ab.** Am Ladegerät antwortet das Telefon meist auch bei gesperrtem Bildschirm, im Akkubetrieb verschwindet es oft genau dann – im Stromsparmodus fast sofort. Aufladen oder entsperren bringt es innerhalb von Sekunden zurück.
- **Ladestand:** Die Gerätekarte zeigt 🔋 mit Prozent und ob das Gerät am Ladegerät hängt; ein Gerät, das nie geantwortet hat, hat einfach keine Akkuzeile.
- **Apple TV / tvOS:** Der Fernseher hat keinen USB-Anschluss und wird über das Netz gekoppelt. Auf dem Apple TV: Einstellungen → Fernbedienungen und Geräte → Fernbedienungs-App und Geräte öffnen und diesen Bildschirm offen lassen — dort erscheint ein Code.

  Was jedes System kann:

  | System | Apple TV in der Liste | Koppeln | Installation von `.ipa` | tvOS 26.4+ |
  | --- | --- | --- | --- | --- |
  | Windows | über Wi-Fi (`_apple-mobdev2`) | `idevicepair -w`, PIN im Konsolenfenster | `ideviceinstaller -n` | ❌ braucht einen Mac mit CoreDevice |
  | Älteres macOS ohne Xcode | über Wi-Fi (`_apple-mobdev2`) | `idevicepair -w`, PIN im GUI-Feld | `ideviceinstaller -n` | ❌ braucht einen Mac mit CoreDevice |
  | Älteres macOS mit Xcode 15+ | CoreDevice (`xcrun devicectl`) | `devicectl manage pair` per Identifier, PIN im GUI | `devicectl device install app` | ✅ |
  | Neueres macOS (26/27) | CoreDevice (`/usr/bin/devicectl`), kein Xcode nötig | `devicectl manage pair` per Identifier, PIN im GUI | `devicectl device install app` | ✅ |

  - **macOS mit CoreDevice** — unter macOS 26/27 gehört CoreDevice zum System, Xcode ist nicht nötig; unter älterem macOS kommt es mit Xcode 15+. Der Fernseher erscheint von selbst in der Liste, mit dem Badge „Xcode“. **Koppeln** drücken und den Code vom Bildschirm eingeben: die App findet das Gerät selbst im Netz und prüft nach der Eingabe, ob es wirklich antwortet — ein falsches „Gekoppelt“ gibt es deshalb nicht.
  - **Ältere macOS ohne Xcode und Windows:** Hier gilt der klassische Weg — **Koppeln** startet `idevicepair -w`, die PIN wird im Eingabefeld eingegeben (unter Windows im geöffneten Konsolenfenster; der fertige Befehl für den Ordner `tools` steht daneben). Das gilt für Fernseher bis **tvOS 26.4**: ab 26.4 hat Apple sowohl das klassische Koppeln als auch das alte Installationsprotokoll entfernt — der Fernseher meldet sich nur noch über RemotePairing, und das beherrscht allein CoreDevice. Ein Fernseher mit tvOS 26.4 oder neuer lässt sich weder von Windows noch von einem älteren macOS koppeln, dafür braucht es einen Mac mit CoreDevice.
  - **Für Apple TV ist netmuxd nicht nötig.** Es findet iPhones im Netz; der Fernseher wird entweder von CoreDevice oder über den klassischen PIN-Weg gekoppelt.
  - Danach läuft die Installation wie beim iPhone: Gerät auswählen und **Installieren** drücken.

## 11. Entwicklermodus

- Standardmäßig aus; erst nach dem Einschalten wird etwas aufgezeichnet, und die Einstellung bleibt erhalten.
- Zeigt jeden Austausch zwischen Browser und Server: Methode, Pfad, HTTP-Status, Antwortzeit und Größe; ein Klick auf die Zeile zeigt die Inhalte.
- Filter nach Text, nur Fehler, Aufzeichnung pausieren, ganzes Protokoll oder einen Eintrag als Textdatei speichern.
- Das Protokoll liegt nur im Speicher des Browsers (letzte 200 Aufrufe) und wird nirgendwohin gesendet.

## 12. Sprache und Design

- Die Schaltfläche in der Kopfzeile wechselt zwischen Deutsch, Englisch, Russisch, Spanisch, Japanisch, Vietnamesisch, Hindi und Chinesisch; bis zur ersten Wahl folgt die Oberfläche der Browsersprache.
- Die Sonne-/Mond-Schaltfläche daneben wechselt zwischen dunklem und hellem Design; beides wird für den nächsten Start gespeichert.

---

Ausführlichste Fassung mit Windows-Fehlerbehebung: [English](GUIDE.en.md) · [Русский](GUIDE.ru.md)
