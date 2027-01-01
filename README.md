# envbind

Keep your API keys, database URLs, and other secrets in your computer's secure
keyring, then load them into a shell or command when you need them.

No more secrets pasted into `.env` files, shell profiles, or shell history.
envbind uses the keyring your system already has (Keychain on macOS, Secret
Service on Linux), so there is no database to run and no daemon to manage.

## What you can do with it

- Save a group of related secrets under a name, like `dev` or `staging`.
- Open a terminal that already has those secrets available.
- Run a single command with those secrets, then forget them.
- Load those secrets into the shell you are already using.
- Load them automatically when you `cd` into a project with
  [direnv](#load-secrets-automatically-when-you-enter-a-folder-direnv).
- Keep the same bindings on several computers with
  [Turso sync](#keep-bindings-in-sync-across-computers-turso).
- Import existing `.env` files or export a binding as dotenv/JSON for
  [interop](#import-and-export-dotenv-files).

A group of secrets is called a **binding**. For example, the `dev` binding
might contain:

```
API_KEY = abc123
DATABASE_URL = postgres://localhost/app
```

## Before you start

- **Linux:** you need a keyring service running and unlocked, such as
  gnome-keyring, KWallet, or KeePassXC. This is usually already set up on a
  desktop.
- **macOS:** Keychain, which is built in.
- **Windows is not supported.** Builds and tested paths target Linux and macOS
  only.
- To check that envbind can reach your keyring:

  ```sh
  envbind vault
  ```

  You should see either nothing (no bindings yet) or a list of names. If you
  see an error, your keyring is locked or unavailable.

## Install

### Download a release

Download the archive for your system from the
[v0.0.3 release page](https://github.com/fazaimron27/envbind/releases/tag/v0.0.3)
(Linux or macOS, Intel or Apple Silicon/ARM).

Example for Linux on a standard Intel/AMD computer:

```sh
curl -LO https://github.com/fazaimron27/envbind/releases/download/v0.0.3/envbind_0.0.3_linux_amd64.tar.gz
curl -LO https://github.com/fazaimron27/envbind/releases/download/v0.0.3/checksums.txt
sha256sum -c checksums.txt --ignore-missing
tar -xzf envbind_0.0.3_linux_amd64.tar.gz envbind
install -Dm755 ./envbind ~/.local/bin/envbind
envbind --version
```

Use `linux_arm64`, `darwin_amd64`, or `darwin_arm64` for other systems.
`~/.local/bin` must be on your `PATH` for the last command to work anywhere.

### Build it yourself

Needs Go 1.26 or newer.

```sh
git clone git@github.com:fazaimron27/envbind.git
cd envbind
go build -o envbind ./cmd/envbind
install -Dm755 ./envbind ~/.local/bin/envbind
```

Or install directly with Go:

```sh
go install github.com/fazaimron27/envbind/cmd/envbind@v0.0.3
```

See [CHANGELOG.md](CHANGELOG.md) for what changed in each release.

## First steps

Start with the text user interface (TUI). It needs no memorized commands.

### Create your first binding

1. Run `envbind`.
2. Press `n` to create a new binding. Type a name, for example `dev`.
3. Press `ctrl+a` to add a key. Type `API_KEY`, press `tab`, then type its
   value. The value is hidden as you type.
4. Press `ctrl+a` again to add more keys, such as `DATABASE_URL`.
5. Press `ctrl+s` to save. Your binding appears in the vault list.

### Use it

- Select `dev` in the list and press `enter` to see its keys. Values are
  hidden (`veiled`). Press `r` to show them (`exposed`), and `r` again to hide
  them.
- Press `enter` on the detail screen to open a new terminal that already has
  these secrets. Close that terminal (`exit`) and they are gone.
- Press `e` to edit, `d` to delete (`burn`), and `q` to quit.

Nothing is written to your shell profile. Your secrets stay in the system
keyring.

### Try it with the command line

```sh
# Save a binding
envbind stash dev API_KEY=secret-value DATABASE_URL=postgres://localhost/app

# See what you have
envbind vault

# Run one command with those secrets
envbind exec dev -- printenv API_KEY

# Open a shell with those secrets
envbind deploy dev
```

`deploy` and `exec` are temporary: when the shell or command ends, the secrets
are gone from that process.

## Three ways to load secrets

### 1. Open a separate shell or run one command

Nothing to set up. Your existing terminal stays untouched.

```sh
envbind deploy dev                 # opens a new shell with dev's keys
envbind exec dev -- make test      # runs one command with dev's keys
```

Use this when you do not want secrets in the shell you are working in.

### 2. Load into the shell you are already using

**Bash or Zsh:**

```sh
eval "$(envbind arm dev)"
```

**Fish:**

```fish
envbind arm dev | source
```

Then `echo $API_KEY` shows the value. Fish has no `eval "$(...)"` form, so it
uses `source`.

Notes:

- `arm` adds or replaces keys. If you switch from `dev` to `prod`, keys that
  only exist in `dev` stay in the shell until you close it, run `unset KEY`
  (Bash/Zsh), or `set -e KEY` (Fish). Starting a fresh shell or using direnv
  avoids this.
- `arm` reads the shell path from your envbind config's `shell` setting first,
  then `$SHELL`, then `/bin/sh`. To force one, use
  `envbind arm --shell /usr/bin/bash dev`.
- Loading secrets in your shell startup file means every program you start
  sees them. Keep that to low-risk development bindings. If you do it, check
  for errors first:

  ```sh
  # Bash/Zsh profile
  if _envbind_out=$(envbind arm dev); then
    eval "$_envbind_out"
  fi
  unset _envbind_out
  ```

  ```fish
  # fish config.fish
  set -l _envbind_out (envbind arm dev 2>/dev/null)
  and eval $_envbind_out
  ```

  Always quote the command substitution (`eval "$(...)"`). Without quotes,
  values with spaces or quotes break.

### 3. Load secrets automatically when you enter a folder (direnv)

[direnv](https://direnv.net/) runs a `.envrc` file when you `cd` into a folder
and restores your previous environment when you leave. envbind works with
direnv through a dedicated helper:

```sh
# Put this in your project's .envrc
eval "$(envbind direnv dev)"
```

Then allow it once:

```sh
direnv allow
```

Now entering the folder loads `dev`'s keys, and leaving unloads them cleanly.

Why this is useful:

- No manual `eval` each time.
- Secrets stay in the keyring; `.envrc` only contains the binding name.
- Works in Bash, Zsh, and Fish, because direnv handles the shell details.
- No leftover keys when you move to another folder.

Notes:

- **Do not put production or high-risk bindings in `.envrc`.** direnv loads
  them automatically on `cd` without asking.
- Your keyring must be unlocked when direnv runs. SSH or headless sessions
  without a keyring service will fail. Check with `envbind vault`.
- `envbind direnv` always uses Bash-style output because direnv evaluates
  `.envrc` with Bash. It ignores your configured shell on purpose.
- Optional shortcut: add this to `~/.config/direnv/direnvrc` and use
  `use envbind dev` in `.envrc`:

  ```sh
  use_envbind() {
    local name="${1:-}"
    if [ -n "$name" ]; then
      eval "$(envbind direnv "$name")"
    else
      eval "$(envbind direnv)"
    fi
  }
  ```

  Then `.envrc` can say `use envbind dev`.

If something goes wrong, run `direnv status` or `direnv reload`.

## TUI guide

Press `n` to create, `enter` to open, `e` to edit, `d` to delete, `s` to sync
(when Turso sync is configured), and `q` to quit. Use `j`/`k` or the arrow keys
to move.

| Where | Keys |
|---|---|
| Vault list | `j`/`k` or arrows move, `enter` open, `n` new, `d` delete, `s` sync, `q` quit |
| Binding detail | `enter` open shell, `r` show/hide values, `e` edit, `esc` back, `q` quit |
| Editor | `tab` next field, `shift+tab` previous, `ctrl+a` add a key, `ctrl+s` save, `esc` cancel |
| Delete prompt | `y` delete, `n` or `esc` keep |
| Discard prompt | `y` throw away changes, `n` or `esc` keep editing |
| Sync conflicts | `l` keep local, `r` use remote, `esc` cancel |

Other things to know:

- Anything is only saved when you press `ctrl+s`.
- To remove a single key, edit the binding and clear that key's row. Empty rows
  are skipped when saving.
- You can paste into a field with your terminal's paste shortcut. Pasted text
  goes into one field at a time.
- If selecting text with the mouse does not work, hold `Shift` while selecting
  or use your terminal's copy shortcut.
- Header shows `loading…`, `saving…`, or `syncing…` while an operation runs.

## Command reference

| Command | What it does |
|---|---|
| `envbind` | Open the TUI |
| `envbind vault` | List saved bindings |
| `envbind stash NAME KEY=VALUE...` | Add or replace keys on a binding |
| `envbind drop NAME KEY` | Remove one key from a binding |
| `envbind burn NAME` | Delete a whole binding |
| `envbind deploy [NAME]` | Open a new shell with the binding |
| `envbind exec [NAME] -- cmd [args...]` | Run one command with the binding |
| `envbind arm [--shell PATH] [NAME]` | Print shell code for your current shell |
| `envbind direnv [NAME]` | Print shell code for a direnv `.envrc` |
| `envbind import --dotenv FILE [NAME]` | Load keys from a `.env` file into a binding |
| `envbind export [--format dotenv\|json] [NAME]` | Print a binding to stdout |
| `envbind sync [status] [--prefer-local\|--prefer-remote]` | Sync bindings with an encrypted Turso database |
| `envbind sync rekey` | Re-encrypt remote rows for a new passphrase |
| `envbind sync purge` | Delete remote tombstones |
| `envbind sync passphrase set\|clear` | Store or remove the sync passphrase in the OS keyring |
| `envbind config [show\|init\|set\|get]` | Show or change default settings |
| `envbind --version` | Print the version |
| `envbind --help` | Show help |

`NAME` can be left out of `deploy`, `exec`, `arm`, and `direnv` after you set
`default_binding` in the config.

## Import and export dotenv files

Moving an existing project? Import its `.env` file into a binding:

```sh
envbind import --dotenv .env dev
```

This merges the file's keys into `dev` (existing keys are overwritten). The
import supports `KEY=VALUE`, optional `export ` prefixes, blank lines and `#`
comments, single/double quoted values, common backslash escapes, multi-line
quoted values, and `=` inside values. Variable interpolation is not performed.
Duplicate keys or malformed lines fail the whole import before anything is
saved. Invalid key names or values are rejected with the key name only.

Print a binding for a tool that reads files, or for inspection:

```sh
envbind export --format dotenv dev    # export KEY='value' lines (eval-safe)
envbind export --format json dev      # JSON object on stdout
```

Both write to stdout only—envbind never creates a `.env` file for you. Redirect
yourself if you need one, and delete it afterwards; plain files are not
protected by the keyring. For tools that require a `.env` file at runtime,
prefer chaining `dotenvx run` or direnv's `dotenv_if_exists` instead of leaving
copies on disk.

## Keep bindings in sync across computers (Turso)

This is optional. It stores your bindings in a [Turso](https://turso.tech/)
database (hosted libSQL) so several computers can share them. Everything is
encrypted on your computer before upload; Turso only ever sees ciphertext.

Requirements:

- A Turso database URL (`libsql://` or `https://`) and auth token. Plain
  `http://` is refused except for localhost.
- A sync passphrase of at least 12 characters that you choose. All computers
  must use the same passphrase. envbind does not store it in the database and
  cannot recover it.

The passphrase is looked up in this order:

1. `ENVBIND_SYNC_KEY` environment variable.
2. The OS keyring under the `sync-passphrase` item (store it once with
   `envbind sync passphrase set`, remove with `sync passphrase clear`).
3. An interactive terminal prompt (CLI only).

The Turso URL and token still come from `TURSO_DATABASE_URL` and
`TURSO_AUTH_TOKEN`. A convenient setup:

```sh
envbind sync passphrase set          # prompts, or copies ENVBIND_SYNC_KEY into keyring
export TURSO_DATABASE_URL="libsql://your-db.turso.io"
export TURSO_AUTH_TOKEN="your-turso-token"
envbind sync
```

Avoid putting the token in your shell profile: environment variables are
readable by other processes running as your user, and the Turso token lets
its holder modify or delete remote rows. Prefer supplying it per command or
from a password manager.

Optionally set `ENVBIND_DEVICE_ID` to name this computer (defaults to its
hostname).

| Variable | Required | What it is |
|---|---|---|
| `TURSO_DATABASE_URL` | yes | `libsql://` or `https://` database URL (plain `http://` only for localhost) |
| `TURSO_AUTH_TOKEN` | yes | Turso auth token |
| `ENVBIND_SYNC_KEY` | no* | Sync passphrase, at least 12 characters; same on every computer. *Optional if stored in the keyring or entered at the prompt. |
| `ENVBIND_DEVICE_ID` | no | Name for this computer shown in sync metadata (default: hostname) |

Then run:

```sh
envbind sync            # two-way sync
envbind sync status     # show what would change, without changing anything
```

In the TUI, press `s` on the vault list to run the same two-way sync. The
header shows `syncing…` while it runs; afterwards a status line reports pushed,
pulled, and unchanged counts. If both sides changed the same key, a conflict
modal lists the keys: press `l` to keep local values, `r` to use remote
values, or `esc` to cancel without resolving.

What happens on a sync:

- New or changed local keys are encrypted and uploaded.
- New or changed remote keys are decrypted and saved into your keyring.
- Removed keys are tracked with tombstones so they disappear on other
  computers too.
- Unchanged keys are left alone.

If both this computer and the remote changed the same key since the last sync,
envbind stops and lists the conflicts instead of choosing for you. Resolve by
running again with one of:

```sh
envbind sync --prefer-local    # keep this computer's value for conflicts
envbind sync --prefer-remote   # use the remote value for conflicts
```

How the encryption works:

- Your passphrase is turned into a key with Argon2id (64 MiB, 3 rounds), salted
  with a random salt stored in the database. The KDF parameters are stored
  alongside the salt (`kdf_params`) so future changes can be versioned;
  unknown or out-of-range parameters from the remote are rejected.
- A signed manifest in remote metadata records a monotonically increasing
  version and a keyed digest of the complete row set. Rows changed, removed,
  or rolled back without the passphrase fail verification before anything is
  applied locally.
- Change the passphrase with `envbind sync rekey` (set
  `ENVBIND_SYNC_NEW_KEY` or enter it at the prompt). It decrypts every remote
  row with the old passphrase, re-encrypts it with the new one, removes the old
  rows, and rewrites the signed manifest and local sync state. Other computers
  must switch to the new passphrase afterwards.
- `envbind sync purge` deletes old tombstones from the database and updates the
  manifest. Do this only after all computers have synced deletions.
- Each row's binding name, key name, and value are encrypted together with
  XChaCha20-Poly1305 using a fresh random 192-bit nonce. The row ID is a keyed hash, so Turso
  cannot read names or values. The encrypted data is also bound to the row's
  `deleted` flag, timestamp, and device ID, so changing that metadata in the
  database makes decryption fail.
- Local sync state is kept in the cache directory (`~/.cache/envbind/sync/`).
  It stores keyed hashes and binding/key names, never secret values, and is
  signed with a key derived from the passphrase so edits or stale restores are
  detected.
- Remote writes and the manifest update happen in one database transaction;
  the manifest version is checked before committing so concurrent syncs fail
  with a conflict instead of leaving mismatched rows.

Things to know:

- **Lose the passphrase, lose the remote copy.** There is no recovery key. Keep
  a backup of the passphrase.
- Turso can see how many rows you have, their sizes, when they change, stable
  keyed row IDs (so it can tell when the same name is reused), and the device
  ID (your hostname unless you set `ENVBIND_DEVICE_ID`).
- Anyone with your Turso token can delete, roll back to older encrypted rows,
  or tamper with rows (tampering makes decryption fail; rollback is accepted as
  a normal remote change).
- Conflicts are not auto-merged; the sync stops until you pick a side.
- Deleted rows stay in Turso as encrypted tombstones until you run
  `envbind sync purge`.
- Anyone with access to the database *and* the passphrase can read your
  secrets, so protect both.
- `envbind sync status` is read-only: on a fresh database it reports
  `initialized=false` without creating tables or salt. Running a real sync
  creates them.
- Windows is not supported; there are no Windows release binaries.

## Settings

Settings are optional. envbind works without any config file.

By default the config file is `~/.config/envbind/config.json` (respects
`$XDG_CONFIG_HOME`). You can point somewhere else with the `ENVBIND_CONFIG`
environment variable.

```sh
envbind config                          # show file path and current settings
envbind config init                     # create config.json with defaults
envbind config set default_binding dev
envbind config get default_binding
```

| Setting | Default | What it does |
|---|---|---|
| `default_binding` | empty | Binding name used when a command is given no `NAME` |
| `shell` | empty | Full path to the shell to open. Empty uses `$SHELL`, then `/bin/sh`. Must be an absolute path. |
| `keyring_service` | `"envbind"` | Name envbind uses inside your OS keyring |

Changing `keyring_service` starts a fresh vault under that name; older bindings
stay under the previous name. You can edit the JSON by hand. Invalid JSON or
unknown settings produce an error naming the file.

With `default_binding` set, these all work without a name:

```sh
eval "$(envbind arm)"              # Bash/Zsh
envbind arm | source               # Fish
envbind deploy
envbind exec -- printenv API_KEY
eval "$(envbind direnv)"           # direnv .envrc
```

## What you can store

- **Binding name:** letters, digits, `.`, `_`, `-`, up to 64 characters, must
  start with a letter or digit.
- **Key names:** letters, digits, underscores; cannot start with a digit; up
  to 128 characters.
- **Values:** any text without a NUL character, up to 8192 characters. Spaces,
  quotes, `=`, and new lines are fine.
- Up to 128 keys per binding.
- TUI fields accept one line per value. Values with new lines can be set from
  the command line:

  ```sh
  envbind stash dev CERT="$(cat cert.pem)"
  ```

## Keeping your secrets safe

What envbind does for you:

- Secrets are stored in the system keyring, not in plain files.
- Values are hidden in the TUI until you press `r`, and hidden again when you
  leave or open a shell.
- Secrets are passed to programs as environment variables, never as command
  arguments, so other users cannot see them in the process list.
- Shell output from `arm`/`direnv` is safely quoted, including quotes,
  backslashes, and new lines.
- Stored names and values are cleaned before display so they cannot send
  hidden control codes to your terminal.
- Turso sync encrypts binding names, key names, and values on your computer
  before upload. The sync passphrase and Turso token are read from environment
  variables and are never written to the config file.
- Config changes are written atomically with user-only permissions.
- Concurrent changes to the vault are serialized so one change cannot erase
  another.

What you should know:

- Programs running as **your own user** can read your environment variables.
  This is how Unix works, not something envbind can prevent.
- Revealed values stay in your terminal's scrollback after you hide them.
- `arm` prints the secrets to your terminal for `eval` to consume. Do not log,
  redirect, or share that output.
- `eval` runs envbind's output as shell commands. Use a trusted `envbind`
  binary and a safe `PATH`.
- Binding names are visible as plain text in your keyring.
- If your keyring service hangs, a command may wait while it finishes the
  keyring call. Waiting for the vault lock is limited to 10 seconds.

## Troubleshooting

**"keyring" errors on Linux or in SSH.**
Your desktop keyring is locked, or there is no keyring service in that
session. Unlock it and run `envbind vault` again. Headless servers usually
have no Secret Service; run envbind in a desktop session or use a keyring
provider that works there.

**`arm` or `direnv` loads nothing.**
Run `envbind vault` to confirm the binding exists, and `envbind arm NAME` to
see the generated shell code. For direnv, check `direnv status` and re-run
`direnv allow` after editing `.envrc`.

**A key stays set after switching bindings with `arm`.**
`arm` does not remove old keys. Close the shell, `unset KEY` (Bash/Zsh), use
`set -e KEY` (Fish), or use direnv so keys unload when you leave the folder.

**A value with a new line is rejected in the TUI.**
TUI fields are single-line. Use `envbind stash` from the command line.

**Performance or keyring size errors with large bindings.**
Large values count against your keyring service's size limits. Keep bindings
small and split unrelated secrets into separate bindings.

## Development

Only needed if you want to build or change envbind.

```sh
make test    # go test -race ./...
make lint    # go vet ./...
make build   # go build ./...
```

UI strings, docs, and code are in English.
