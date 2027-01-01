# Changelog

## Unreleased

- Add `envbind direnv [NAME]` helper for direnv `.envrc` files.

## [0.0.1] - 2027-01-01

First release.

- TUI vault for creating, editing, revealing, and deleting credential bindings.
- CLI: `vault`, `stash`, `drop`, `burn`, `arm`, `deploy`, `exec`, `config`, `--version`.
- OS keyring storage (Linux Secret Service, macOS Keychain) with indexed bindings and file-locked transactions.
- Bind keys in the current shell via `arm` (Bash/Zsh `eval`, Fish `source`) or launch a credential-scoped process via `deploy`/`exec`.
- JSON config at `$XDG_CONFIG_HOME/envbind/config.json` (`default_binding`, `shell`, `keyring_service`).
- Built-in defaults, English UI, atomic config writes, strict config parsing, quoted shell output, and TUI display sanitization.
