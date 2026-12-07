# ansible-menu

[English](README.md) | [Українська](README.uk.md) | **Русский**

<p align="center">
  <a href="https://github.com/extoor/ansible-menu/actions/workflows/ci.yml?query=branch%3Amain"><img src="https://github.com/extoor/ansible-menu/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/extoor/ansible-menu/releases"><img src="https://img.shields.io/github/v/release/extoor/ansible-menu" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="License: MIT"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/extoor/ansible-menu?logo=go" alt="Go">
</p>

Терминальный интерфейс (в стиле btop / lazygit), чтобы **проверять и запускать плейбуки Ansible из репозитория** со
своей машины: выбрать плейбук, хосты и параметры, посмотреть вывод `--check --diff`, затем применить по `y`. Небольшая
локальная замена веб-запускалке вроде Semaphore: SSH-ключи, пароли vault и секреты остаются там, где лежат, ничего не
слушает сеть.

- В списке все `*.yml` / `*.yaml` в корне репозитория и в `playbooks/`, которые являются списком plays. Новый плейбук
  появляется сам; другой YAML (`requirements.yml`, файлы переменных) пропускается.
- Блок комментариев в начале плейбука показывается как его описание. Строки в нём с командой `ansible-playbook …`
  становятся **пресетами**: их `-l`, `-e`, `-t`, `--skip-tags` и `--check` заполняют форму запуска.
- Форма запуска: режим (переключатель), хосты (галочками в списке групп и хостов плейбука или шаблоном вручную; видно,
  каких хостов коснётся запуск), extra vars (`-e`), теги, пропускаемые теги, пресеты. **`enter` никогда не запускает**:
  запуск только кнопкой Start, через подтверждение с режимом, хостами и командами, и только по `y`.
- Режимы:

  | Режим | Этапы |
  |---|---|
  | `check` | syntax check → `--list-hosts` → `--check --diff` |
  | `check+apply` | то же, затем **`y`** → применение `--diff` |
  | `apply` | syntax check → `--list-hosts` → **`y`** → применение `--diff` |
  | `syntax` | `--syntax-check` |
  | `lint` | `ansible-lint <плейбук>` (если он установлен) |

  Ни один хост не меняется, пока не нажата `y`. Неудачная проверка останавливает `check+apply`.
- Консоль в реальном времени, PLAY RECAP по хостам в панели этапов, лог каждого запуска и история запусков по
  плейбуку (время в местном поясе). Форма начинается с полей последнего запуска этого плейбука.
- `ctrl+c` во время запуска шлёт SIGINT Ansible и его воркерам (он доделывает текущую задачу и печатает recap);
  второй `ctrl+c` их убивает.

![ansible-menu: плейбуки, детали и история запусков](docs/screenshot-list.svg)

Форма запуска, здесь с заполненным пресетом из шапки плейбука:

![ansible-menu: форма запуска](docs/screenshot-form.svg)

Запуск `check+apply`: проверка закончена, PLAY RECAP в панели этапов, применение ждёт `y`:

![ansible-menu: запуск ждёт y](docs/screenshot-run.svg)

На скриншотах выдуманные данные (`make screenshots` рисует их заново).

## Установка

Архивы для macOS и Linux (arm64, amd64) прикреплены к каждому
[релизу](https://github.com/extoor/ansible-menu/releases), вместе с `SHA256SUMS`:

```bash
v=0.3.1; f=ansible-menu_${v}_$(uname -s | tr A-Z a-z)_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz
curl -fLO https://github.com/extoor/ansible-menu/releases/download/v$v/$f
curl -fL https://github.com/extoor/ansible-menu/releases/download/v$v/SHA256SUMS | grep " $f\$" | shasum -a 256 -c
tar -xzf $f ansible-menu && install -m 755 ansible-menu ~/bin/ansible-menu && rm ansible-menu $f
ansible-menu --set-root ~/src/<repo>   # один раз
```

У каждого архива есть аттестация происхождения сборки (собран workflow этого репозитория из этого тега):
`gh attestation verify $f -R extoor/ansible-menu`.

Из исходников: `make build` (нужен только Go) даёт `bin/ansible-menu`.

Для работы нужны `ansible-playbook` и `ansible-inventory` в `PATH`; `ansible-lint` по желанию.

## Использование

```bash
ansible-menu                     # внутри репозитория или в сохранённом по умолчанию
ansible-menu --root ~/src/<repo>
ansible-menu --list              # плейбуки и их последний запуск, без TUI
```

Клавиши: `↑↓`/`jk` выбор • `enter` форма запуска • `r` перечитать инвентарь • `q` выход.
В форме (открывается под Details, на месте History): `↑↓`/`tab` поле (на краях останавливается) • `←→`/`space`
сменить режим или пресет • `enter` действует на поле и остаётся на нём: на хостах, тегах и пропускаемых тегах открывает
список, на пресете заполняет поля, на кнопке Start (последняя строка, только через `↓`) открывает подтверждение •
`esc` назад к списку.
Подтверждение: `y` запустить • `n`/`esc` назад к форме.
Список хостов / тегов: ввод фильтрует • `↑↓` перемещение • `space` галочка • `ctrl+a` все показанные / ни одного • `ctrl+x`
снять все • `enter` готово • `esc` отмена. Не отмечен ни один хост: все хосты плейбука; в списке тегов видно, у скольких
задач каждый тег, и специальные `tagged` / `untagged` (читается локально через `ansible-playbook --list-tasks`).
Во время запуска: `y` применить / `n` отменить на вопросе • `ctrl+c` остановить (дважды: убить) • `enter` назад к
форме.
Консоль: колесо мыши, `↑↓`, `pgup`/`pgdn`, `ctrl+u`/`ctrl+d`, `g`/`G` начало / конец, `f` следить за выводом.
Панели: тянуть границу мышью или `<` `>` ширина, `{` `}` высота деталей, `=` сброс (хранится в
`~/.config/ansible-menu/layout`). Чтобы выделить текст, держать `Option` (macOS) или `Shift`: мышь занята TUI.

Ansible запускается в папке репозитория с закрытым stdin: запрос пароля (`--ask-become-pass`, `--ask-vault-pass`,
`vars_prompt`) сразу падает, а не вешает TUI. Вместо этого: `ansible.cfg`, SSH-агент, sudo без пароля или файл /
скрипт с паролем vault.

### Репозиторий и инвентарь

Репозиторий: первое из `--root <dir>`, `$ANSIBLE_MENU_ROOT`, `~/.config/ansible-menu/config` (пишет `--set-root`),
git-корень текущей папки (если в нём есть `ansible.cfg`, папка `playbooks/` или плейбук), текущая папка.

Инвентарь (`-i`): первое из `--inventory`, `$ANSIBLE_MENU_INVENTORY`; не передаётся, если его задаёт
`$ANSIBLE_INVENTORY` или `ansible.cfg` репозитория; иначе `inventory`, `inventories`, `hosts`, `hosts.yml`,
`inventory.yml`, … в репозитории. В шапке видно, какой выбран и откуда.

### Логи и история

| Что | Где |
|---|---|
| вывод каждого запуска (без цветов) | `<repo>/logs/ansible-menu/<время UTC>-<плейбук>-<режим>.log` |
| история (JSON lines, время в RFC 3339) | `<repo>/logs/ansible-menu/history.jsonl` |
| собственный лог программы | `<repo>/logs/ansible-menu/ansible-menu.log` |

`--logs <dir>` переносит их. Папка и файлы доступны только владельцу: `--diff` может напечатать секреты из шаблонов.
Папку держать вне git (`logs/` в `.gitignore`).

Значения extra vars с «секретным» именем (`*pass*`, `*token*`, `*secret*`, `*key*`, …) показываются и сохраняются как
`***` в командной строке, истории и логе программы; лог запуска содержит вывод самого Ansible, который скрывает то, что
скрывает `no_log`. Скрытое значение форма никогда не подставляет снова.

Лог программы: `--log-level` / `$ANSIBLE_MENU_LOG_LEVEL` (`debug`, `info`, `warn`, `error`, по компонентам:
`info,ansible=debug`; компоненты `main`, `discover`, `inventory`, `ansible`), `--log-format text|json` /
`$ANSIBLE_MENU_LOG_FORMAT`.

## Разработка

```bash
make test        # go test ./... (интеграционный тест запускает настоящий плейбук на localhost, если есть Ansible)
make build
ANSIBLE_MENU_SHOW=1 go test -run TestViews -v   # напечатать экраны
make screenshots # перерисовать docs/screenshot-*.svg
```

Каждое изменение повышает [VERSION](VERSION) и добавляет запись в [CHANGELOG](CHANGELOG.md); тег `vX.Y.Z` собирает
релиз.

## Лицензия

[MIT](LICENSE)
