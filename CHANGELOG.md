# Changelog

Versions follow [semver](https://semver.org): the number is in [VERSION](VERSION) and is compiled into the binary
(`ansible-menu --version`, TUI header). Every change bumps it and adds an entry here.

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
