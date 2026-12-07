# ansible-menu

**English** | [Українська](README.uk.md) | [Русский](README.ru.md)

<p align="center">
  <a href="https://github.com/extoor/ansible-menu/actions/workflows/ci.yml?query=branch%3Amain"><img src="https://github.com/extoor/ansible-menu/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/extoor/ansible-menu/releases"><img src="https://img.shields.io/github/v/release/extoor/ansible-menu" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="License: MIT"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/extoor/ansible-menu?logo=go" alt="Go">
</p>

A terminal UI (btop / lazygit style) to **check and run the Ansible playbooks of a repository** from your own machine:
pick a playbook, the hosts and the options, look at the `--check --diff` output, then apply with `y`. A small,
local alternative to a web runner such as Semaphore: the SSH keys, vault passwords and secrets stay where they are,
nothing listens on the network.

- Every `*.yml` / `*.yaml` at the top of the repository and in `playbooks/` that is a list of plays is listed. Add a
  playbook and it shows up; other YAML (`requirements.yml`, vars files) is left out.
- The comment block at the top of a playbook is shown as its description. Lines in it with an `ansible-playbook …`
  command become **presets**: their `-l`, `-e`, `-t`, `--skip-tags` and `--check` fill the run form.
- The run form: mode (radio buttons), hosts (tick groups and hosts of the playbook in a list, or type a pattern; the
  hosts the run touches are shown), extra vars (`-e`), tags, skip tags, presets. **`enter` never starts a run**: it
  starts from the Start button, through a confirmation with the mode, the hosts and the commands, and only on `y`.
- Modes:

  | Mode | Stages |
  |---|---|
  | `check` | syntax check → `--list-hosts` → `--check --diff` |
  | `check+apply` | the same, then **`y`** → apply `--diff` |
  | `apply` | syntax check → `--list-hosts` → **`y`** → apply `--diff` |
  | `syntax` | `--syntax-check` |
  | `lint` | `ansible-lint <playbook>` (offered when it is installed) |

  Nothing changes a host before you press `y`. A failed check stops `check+apply`.
- A live console, the PLAY RECAP per host in the stages panel, a log file per run and a history of the runs (time
  shown in your local zone) per playbook. The form starts from the fields of the last run of that playbook.
- `ctrl+c` during a run sends SIGINT to Ansible and its workers (it ends the current task and prints the recap); a
  second `ctrl+c` kills them.

![ansible-menu: the playbooks, the details and the history of runs](docs/screenshot-list.svg)

The run form, here with a preset from the playbook header filled in:

![ansible-menu: the run form](docs/screenshot-form.svg)

A `check+apply` run: the check is done, the PLAY RECAP is in the stages panel, the apply waits for `y`:

![ansible-menu: a run waiting for y](docs/screenshot-run.svg)

The screenshots use made-up data (`make screenshots` draws them again).

## Install

Archives for macOS and Linux (arm64, amd64) are attached to every
[release](https://github.com/extoor/ansible-menu/releases), with `SHA256SUMS`:

```bash
v=0.3.1; f=ansible-menu_${v}_$(uname -s | tr A-Z a-z)_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz
curl -fLO https://github.com/extoor/ansible-menu/releases/download/v$v/$f
curl -fL https://github.com/extoor/ansible-menu/releases/download/v$v/SHA256SUMS | grep " $f\$" | shasum -a 256 -c
tar -xzf $f ansible-menu && install -m 755 ansible-menu ~/bin/ansible-menu && rm ansible-menu $f
ansible-menu --set-root ~/src/<repo>   # once
```

Each archive has a build provenance attestation (built by this repository's workflow from that tag):
`gh attestation verify $f -R extoor/ansible-menu`.

From source: `make build` (Go only) gives `bin/ansible-menu`.

Needs at run time: `ansible-playbook` and `ansible-inventory` in `PATH`; `ansible-lint` is optional.

## Use

```bash
ansible-menu                     # inside the repo, or the saved default
ansible-menu --root ~/src/<repo>
ansible-menu --list              # playbooks and their last run, no TUI
```

Keys: `↑↓`/`jk` select • `enter` run form • `r` reload the inventory • `q` quit.
In the form (it opens under Details, in place of History): `↑↓`/`tab` field (stops at the ends) • `←→`/`space` change
the mode or the preset • `enter` acts on the field and stays there: on hosts, tags or skip tags it opens the list, on
the preset it fills the fields, on the Start button (the last line, reached only with `↓`) it opens the confirmation
• `esc` back to the list.
Confirmation: `y` start • `n`/`esc` back to the form.
Host / tag list: type to filter • `↑↓` move • `space` tick • `ctrl+a` all shown / none • `ctrl+x` clear • `enter` done •
`esc` cancel. No host ticked means every host of the playbook; the tag list shows how many tasks have each tag and
the special `tagged` / `untagged` (read locally with `ansible-playbook --list-tasks`).
In a run: `y` apply / `n` cancel at the question • `ctrl+c` stop (twice: kill) • `enter` back to the form.
Console: mouse wheel, `↑↓`, `pgup`/`pgdn`, `ctrl+u`/`ctrl+d`, `g`/`G` top / bottom, `f` follow on / off.
Panels: drag a border with the mouse, or `<` `>` width, `{` `}` details height, `=` reset (kept in
`~/.config/ansible-menu/layout`). To select text hold `Option` (macOS) or `Shift`: the mouse is captured.

Ansible runs in the repository folder with stdin closed: a prompt (`--ask-become-pass`, `--ask-vault-pass`,
`vars_prompt`) fails at once instead of hanging the TUI. Use `ansible.cfg`, an SSH agent, passwordless sudo or a vault
password file / script instead.

### Repository and inventory

The repository is the first of: `--root <dir>`, `$ANSIBLE_MENU_ROOT`, `~/.config/ansible-menu/config` (written by
`--set-root`), the git root of the current directory (when it has an `ansible.cfg`, a `playbooks/` folder or a
playbook), the current directory.

The inventory (`-i`) is the first of: `--inventory`, `$ANSIBLE_MENU_INVENTORY`; none when `$ANSIBLE_INVENTORY` or the
repository's `ansible.cfg` sets one; else `inventory`, `inventories`, `hosts`, `hosts.yml`, `inventory.yml`, … in the
repository. The header shows which one and where it came from.

### Logs and history

| What | Where |
|---|---|
| output of each run (no colours) | `<repo>/logs/ansible-menu/<UTC time>-<playbook>-<mode>.log` |
| history (JSON lines, RFC 3339 times) | `<repo>/logs/ansible-menu/history.jsonl` |
| the tool's own log | `<repo>/logs/ansible-menu/ansible-menu.log` |

`--logs <dir>` moves them. The folder and the files are readable by the owner only: `--diff` can print secrets
from templates. Keep the folder out of git (`logs/` in `.gitignore`).

Values of extra vars whose name looks secret (`*pass*`, `*token*`, `*secret*`, `*key*`, …) are shown and stored as
`***` in the command line, the history and the tool's log; the run log keeps Ansible's own output, which hides what
`no_log` hides. The form never refills a redacted value.

The tool's log: `--log-level` / `$ANSIBLE_MENU_LOG_LEVEL` (`debug`, `info`, `warn`, `error`, per component:
`info,ansible=debug`; components `main`, `discover`, `inventory`, `ansible`), `--log-format text|json` /
`$ANSIBLE_MENU_LOG_FORMAT`.

## Development

```bash
make test        # go test ./... (the integration test runs a real playbook on localhost if Ansible is installed)
make build
ANSIBLE_MENU_SHOW=1 go test -run TestViews -v   # print the screens
make screenshots # redraw docs/screenshot-*.svg
```

Every change bumps [VERSION](VERSION) and adds a [CHANGELOG](CHANGELOG.md) entry; a `vX.Y.Z` tag builds the release.

## License

[MIT](LICENSE)
