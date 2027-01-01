# Changelog

## [0.0.3] - 2027-01-01

- Add `envbind import --dotenv FILE [NAME]` and `envbind export --format dotenv|json [NAME]`.
- Add sync rekeying (`envbind sync rekey`), tombstone purge (`envbind sync purge`), and keyring/interactive passphrase storage (`envbind sync passphrase set|clear`).
- Add signed remote manifest (canonical row-set root, KDF binding, monotonic version) and manifest-version conflict guard in atomic batch commits.
- Harden sync crypto: XChaCha20-Poly1305 with 192-bit nonces, exact version-1 KDF parameter profile, signed local sync state, constant-time MAC comparisons.
- Add TUI conflict resolution modal (`l` keep local, `r` use remote, `esc` cancel).
- Add live integration tests (real keyring + Turso), PTY TUI test, real shell e2e tests, sync fuzz tests; independent review fixes.
- Release artifacts: SBOM per archive and cosign signature for checksums.
- Document Windows as unsupported.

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
