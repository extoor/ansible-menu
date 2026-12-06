# Changelog

Versions follow [semver](https://semver.org): the number is in [VERSION](VERSION) and is compiled into the binary
(`ansible-menu --version`, TUI header). Every change bumps it and adds an entry here.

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
