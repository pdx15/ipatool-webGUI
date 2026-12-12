# 📚 Инструкции / Guides

Интерфейс ipatool GUI говорит на восьми языках — руководство тоже. Выберите язык:

| Язык | Language | Инструкция |
| --- | --- | --- |
| Русский | Russian | [GUIDE.ru.md](GUIDE.ru.md) |
| English | Английский | [GUIDE.en.md](GUIDE.en.md) |
| Deutsch | Немецкий | [GUIDE.de.md](GUIDE.de.md) |
| Español | Испанский | [GUIDE.es.md](GUIDE.es.md) |
| 日本語 | Японский | [GUIDE.ja.md](GUIDE.ja.md) |
| Tiếng Việt | Вьетнамский | [GUIDE.vi.md](GUIDE.vi.md) |
| 简体中文 | Китайский | [GUIDE.zh.md](GUIDE.zh.md) |
| हिन्दी | Хинди | [GUIDE.hi.md](GUIDE.hi.md) |

Все руководства описывают одни и те же вкладки в одном и том же порядке, а названия кнопок в них совпадают с тем, что видно на экране.

Самое подробное — русское и английское: только в них дополнительно разобраны проблемы Windows (служба Apple, Bonjour, netmuxd, сопряжение Apple TV по PIN, что делать, если телефон пропал из Wi-Fi).

## Как добавить язык

1. Скопируйте `GUIDE.en.md` в `GUIDE.<код>.md`. Код берётся из имени файла локализации в `cmd/gui_assets/locales/` — тот же список, что в `index.json`.
2. Переведите текст, оставив названия кнопок ровно такими, как в интерфейсе на этом языке (их можно взять из `cmd/gui_assets/locales/<код>.json`).
3. Добавьте строку в таблицу выше.

## Adding a language

1. Copy `GUIDE.en.md` to `GUIDE.<code>.md`, where `<code>` is the locale file name in `cmd/gui_assets/locales/`.
2. Translate it, keeping button labels exactly as they appear in the interface for that language.
3. Add a row to the table above.
