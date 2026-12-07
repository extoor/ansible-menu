# ansible-menu

[English](README.md) | **Українська** | [Русский](README.ru.md)

<p align="center">
  <a href="https://github.com/extoor/ansible-menu/actions/workflows/ci.yml?query=branch%3Amain"><img src="https://github.com/extoor/ansible-menu/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/extoor/ansible-menu/releases"><img src="https://img.shields.io/github/v/release/extoor/ansible-menu" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="License: MIT"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/extoor/ansible-menu?logo=go" alt="Go">
</p>

Термінальний інтерфейс (у стилі btop / lazygit), щоб **перевіряти й запускати плейбуки Ansible з репозиторію** зі
своєї машини: вибрати плейбук, хости й параметри, подивитися вивід `--check --diff`, потім застосувати по `y`.
Невелика локальна заміна веб-запускалці на кшталт Semaphore: SSH-ключі, паролі vault і секрети лишаються там, де
лежать, ніщо не слухає мережу.

- У списку всі `*.yml` / `*.yaml` у корені репозиторію та в `playbooks/`, які є списком plays. Новий плейбук
  з'являється сам; інший YAML (`requirements.yml`, файли змінних) пропускається.
- Блок коментарів на початку плейбука показується як його опис. Рядки в ньому з командою `ansible-playbook …`
  стають **пресетами**: їхні `-l`, `-e`, `-t`, `--skip-tags` і `--check` заповнюють форму запуску.
- Форма запуску: режим (перемикач), хости (галочками у списку груп і хостів плейбука або шаблоном вручну; видно, яких
  хостів торкнеться запуск), extra vars (`-e`), теги, теги для пропуску, пресети. **`enter` ніколи не запускає**:
  запуск лише кнопкою Start, через підтвердження з режимом, хостами й командами, і лише по `y`.
- Режими:

  | Режим | Етапи |
  |---|---|
  | `check` | syntax check → `--list-hosts` → `--check --diff` |
  | `check+apply` | те саме, потім **`y`** → застосування `--diff` |
  | `apply` | syntax check → `--list-hosts` → **`y`** → застосування `--diff` |
  | `syntax` | `--syntax-check` |
  | `lint` | `ansible-lint <плейбук>` (якщо він встановлений) |

  Жоден хост не змінюється, доки не натиснуто `y`. Невдала перевірка зупиняє `check+apply`.
- Консоль у реальному часі, PLAY RECAP по хостах у панелі етапів, лог кожного запуску та історія запусків по
  плейбуку (час у місцевому поясі). Форма починається з полів останнього запуску цього плейбука.
- `ctrl+c` під час запуску надсилає SIGINT Ansible та його воркерам (він завершує поточне завдання й друкує recap);
  другий `ctrl+c` їх вбиває.

![ansible-menu: плейбуки, деталі та історія запусків](docs/screenshot-list.svg)

Форма запуску, тут із заповненим пресетом із шапки плейбука:

![ansible-menu: форма запуску](docs/screenshot-form.svg)

Запуск `check+apply`: перевірку завершено, PLAY RECAP у панелі етапів, застосування чекає на `y`:

![ansible-menu: запуск чекає на y](docs/screenshot-run.svg)

На скриншотах вигадані дані (`make screenshots` малює їх заново).

## Встановлення

Архіви для macOS і Linux (arm64, amd64) додані до кожного
[релізу](https://github.com/extoor/ansible-menu/releases), разом із `SHA256SUMS`:

```bash
v=0.3.1; f=ansible-menu_${v}_$(uname -s | tr A-Z a-z)_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz
curl -fLO https://github.com/extoor/ansible-menu/releases/download/v$v/$f
curl -fL https://github.com/extoor/ansible-menu/releases/download/v$v/SHA256SUMS | grep " $f\$" | shasum -a 256 -c
tar -xzf $f ansible-menu && install -m 755 ansible-menu ~/bin/ansible-menu && rm ansible-menu $f
ansible-menu --set-root ~/src/<repo>   # один раз
```

Кожен архів має атестацію походження збірки (зібраний workflow цього репозиторію з цього тегу):
`gh attestation verify $f -R extoor/ansible-menu`.

З вихідного коду: `make build` (потрібен лише Go) дає `bin/ansible-menu`.

Для роботи потрібні `ansible-playbook` і `ansible-inventory` у `PATH`; `ansible-lint` за бажанням.

## Використання

```bash
ansible-menu                     # усередині репозиторію або в збереженому за замовчуванням
ansible-menu --root ~/src/<repo>
ansible-menu --list              # плейбуки та їхній останній запуск, без TUI
```

Клавіші: `↑↓`/`jk` вибір • `enter` форма запуску • `r` перечитати інвентар • `q` вихід.
У формі (відкривається під Details, на місці History): `↑↓`/`tab` поле (на краях зупиняється) • `←→`/`space`
змінити режим або пресет • `enter` діє на поле й лишається на ньому: на хостах, тегах і тегах для пропуску відкриває
список, на пресеті заповнює поля, на кнопці Start (останній рядок, лише через `↓`) відкриває підтвердження • `esc`
назад до списку.
Підтвердження: `y` запустити • `n`/`esc` назад до форми.
Список хостів / тегів: введення фільтрує • `↑↓` переміщення • `space` галочка • `ctrl+a` усі показані / жодного • `ctrl+x`
зняти всі • `enter` готово • `esc` скасування. Не відмічено жодного хоста: усі хости плейбука; у списку тегів видно, у
скількох завдань кожен тег, і спеціальні `tagged` / `untagged` (читається локально через `ansible-playbook --list-tasks`).
Під час запуску: `y` застосувати / `n` скасувати на питанні • `ctrl+c` зупинити (двічі: вбити) • `enter` назад до
форми.
Консоль: коліщатко миші, `↑↓`, `pgup`/`pgdn`, `ctrl+u`/`ctrl+d`, `g`/`G` початок / кінець, `f` стежити за виводом.
Панелі: тягнути межу мишею або `<` `>` ширина, `{` `}` висота деталей, `=` скидання (зберігається в
`~/.config/ansible-menu/layout`). Щоб виділити текст, тримати `Option` (macOS) або `Shift`: миша зайнята TUI.

Ansible запускається в теці репозиторію із закритим stdin: запит пароля (`--ask-become-pass`, `--ask-vault-pass`,
`vars_prompt`) одразу падає, а не вішає TUI. Замість цього: `ansible.cfg`, SSH-агент, sudo без пароля або файл /
скрипт із паролем vault.

### Репозиторій та інвентар

Репозиторій: перше з `--root <dir>`, `$ANSIBLE_MENU_ROOT`, `~/.config/ansible-menu/config` (пише `--set-root`),
git-корінь поточної теки (якщо в ньому є `ansible.cfg`, тека `playbooks/` або плейбук), поточна тека.

Інвентар (`-i`): перше з `--inventory`, `$ANSIBLE_MENU_INVENTORY`; не передається, якщо його задає
`$ANSIBLE_INVENTORY` або `ansible.cfg` репозиторію; інакше `inventory`, `inventories`, `hosts`, `hosts.yml`,
`inventory.yml`, … у репозиторії. У шапці видно, який вибрано й звідки.

### Логи та історія

| Що | Де |
|---|---|
| вивід кожного запуску (без кольорів) | `<repo>/logs/ansible-menu/<час UTC>-<плейбук>-<режим>.log` |
| історія (JSON lines, час у RFC 3339) | `<repo>/logs/ansible-menu/history.jsonl` |
| власний лог програми | `<repo>/logs/ansible-menu/ansible-menu.log` |

`--logs <dir>` переносить їх. Тека та файли доступні лише власнику: `--diff` може надрукувати секрети з шаблонів.
Теку тримати поза git (`logs/` у `.gitignore`).

Значення extra vars із «секретним» ім'ям (`*pass*`, `*token*`, `*secret*`, `*key*`, …) показуються й зберігаються як
`***` у командному рядку, історії та лозі програми; лог запуску містить вивід самого Ansible, який приховує те, що
приховує `no_log`. Приховане значення форма ніколи не підставляє знову.

Лог програми: `--log-level` / `$ANSIBLE_MENU_LOG_LEVEL` (`debug`, `info`, `warn`, `error`, по компонентах:
`info,ansible=debug`; компоненти `main`, `discover`, `inventory`, `ansible`), `--log-format text|json` /
`$ANSIBLE_MENU_LOG_FORMAT`.

## Розробка

```bash
make test        # go test ./... (інтеграційний тест запускає справжній плейбук на localhost, якщо є Ansible)
make build
ANSIBLE_MENU_SHOW=1 go test -run TestViews -v   # надрукувати екрани
make screenshots # перемалювати docs/screenshot-*.svg
```

Кожна зміна підвищує [VERSION](VERSION) і додає запис у [CHANGELOG](CHANGELOG.md); тег `vX.Y.Z` збирає реліз.

## Ліцензія

[MIT](LICENSE)
