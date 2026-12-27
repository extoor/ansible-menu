# Changelog

Versions follow [semver](https://semver.org): the number is in [VERSION](VERSION) and is compiled into the binary
(`ansible-menu --version`, TUI header). Every change bumps it and adds an entry here.

## 0.3.5 (2026-12-27)

- Terminal libraries updated: bubbletea 1.3.11, bubbles 1.0.1, lipgloss 1.1.1, x/ansi 0.12.0, termenv 0.16.0. No
  change in the interface (the screenshots differ only in the version and the dates).
- CI: actions/setup-go and actions/setup-python 7.

## 0.3.4 (2026-12-07)

- CI: `ci.yml` (tests, vet, govulncheck) runs on pushes that touch code, modules or the workflow, not on docs-only
  ones; the secrets scan, the binaries check and the VERSION / CHANGELOG check moved to `checks.yml`, which runs on
  every push.

## 0.3.3 (2026-12-07)

- README: screenshots of the list, the run form and a run waiting for `y` (`docs/screenshot-*.svg`), drawn from the
  real views with made-up data by `make screenshots` (a test; the run goes against a stub `ansible-playbook`).
- Host counts say "1 host", not "1 hosts" (form, header, history, stages).

## 0.3.2 (2026-12-07)

- CI: gitleaks runs as its container over the whole history instead of gitleaks-action, which failed on the first
  push (a range starting at the root commit).

## 0.3.1 (2026-12-06)

- The preset line starts at "none": before, it always showed the first example of the playbook header, which looked
  as if it were chosen. `←→` browse none → 1 … n → none; an example not filled in yet says so, a filled-in one shows
  "✓ filled in". A preset never changes anything until `enter` on it.

## 0.3.0 (2026-12-06)

- Tags and skip tags are ticked in a list too (`enter` on the field): the tags of the playbook with the number of
  tasks that have each (read locally with `ansible-playbook --list-tasks`, once per change of the file), plus the
  special `tagged` / `untagged`. The known tags are shown under the tag fields.
- `enter` never moves the focus any more: it opens the list of the field or fills the preset and stays there. Only
  `↑↓` / `tab` move, and they stop at the first and the last field instead of wrapping, so the Start button is reached
  only on purpose.
- The Details panel stays where it is when the run form opens; the form takes the place of History (the lower panel is
  taller by default).

## 0.2.0 (2026-12-06)

A run cannot start by accident any more.

- `enter` in the form never starts a run: it moves to the next field. A run starts only from the **Start** button,
  through a confirmation that shows the mode, the hosts (a warning when it is every host of the playbook), the extra
  vars and the commands; `y` there starts it, `n` / `esc` goes back. The modes that change hosts still ask `y` again
  before the apply stage.
- Hosts are picked from a list with check boxes (`enter` on the hosts field): the groups and hosts of the playbook,
  type to filter, `space` ticks, hosts of a ticked group are marked, the selection becomes the limit. A pattern can
  still be typed by hand.
- The mode is a row of radio buttons; a mode that changes hosts is shown in yellow. Each field shows its own keys in
  the footer. Hosts are sorted with numbers as numbers (`node3` before `node10`).
- Removed: `tab` completion of the limit (the host list replaces it).

## 0.1.0 (2026-12-06)

First version.

- TUI: the playbooks of a repository (top and `playbooks/`), their description and presets from the header comment,
  the history of their runs.
- Run form: mode (`check`, `check+apply`, `apply`, `syntax`, `lint`), limit with completion from the inventory and a
  preview of the selected hosts, extra vars, tags, skip tags, the command.
- Runs in stages with a live console, a `y` / `n` question before any change, the PLAY RECAP per host, a log file per
  run and a history (`history.jsonl`); `ctrl+c` stops Ansible with SIGINT, twice kills it.
- Secret-looking extra vars are redacted in the command line, the history and the logs.
- `--list` prints the playbooks and their last run; logging with `--log-level` per component and `--log-format`.
