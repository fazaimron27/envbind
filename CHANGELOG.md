# Changelog

## [0.0.2] - 2027-01-01

- Add `envbind sync [status] [--prefer-local|--prefer-remote]` for encrypted Turso sync (Argon2id + AES-256-GCM client-side encryption).
- Add `s` key in the TUI vault list to run a sync and show the result or conflict error.
- Sync hardening: authenticated row metadata (deleted flag, timestamp, device), versioned KDF parameters stored remotely, minimum 12-character passphrase, HTTPS required (localhost HTTP allowed), sanitized remote error text, read-only `sync status` on uninitialized remotes.
- Add `envbind direnv [NAME]` helper for direnv `.envrc` files.

## [0.0.1] - 2027-01-01

First release.

- TUI vault for creating, editing, revealing, and deleting credential bindings.
- CLI: `vault`, `stash`, `drop`, `burn`, `arm`, `deploy`, `exec`, `config`, `--version`.
- OS keyring storage (Linux Secret Service, macOS Keychain) with indexed bindings and file-locked transactions.
- Bind keys in the current shell via `arm` (Bash/Zsh `eval`, Fish `source`) or launch a credential-scoped process via `deploy`/`exec`.
- JSON config at `$XDG_CONFIG_HOME/envbind/config.json` (`default_binding`, `shell`, `keyring_service`).
- Built-in defaults, English UI, atomic config writes, strict config parsing, quoted shell output, and TUI display sanitization.
