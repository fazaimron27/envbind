# envbind

Credential environment manager for shells. Store named bindings (sets of
`KEY=VALUE` pairs) in your OS keyring, then inject them into a shell or a
single command. `envbind` never edits shell rc files, `/etc`, or runs a daemon.

## Requirements

- Go 1.26 to build
- Linux: a running Secret Service (gnome-keyring, KWallet, or KeePassXC) with an
  unlocked collection
- macOS: Keychain (default)

## Install

Download a release binary for v0.0.1 (Linux/macOS, amd64/arm64) from
[GitHub Releases](https://github.com/fazaimron27/envbind/releases/tag/v0.0.1):

```sh
curl -LO https://github.com/fazaimron27/envbind/releases/download/v0.0.1/envbind_0.0.1_linux_amd64.tar.gz
curl -LO https://github.com/fazaimron27/envbind/releases/download/v0.0.1/checksums.txt
sha256sum -c checksums.txt --ignore-missing
tar -xzf envbind_0.0.1_linux_amd64.tar.gz envbind
install -Dm755 ./envbind ~/.local/bin/envbind   # optional: put it on PATH
envbind --version
```

Replace `linux_amd64` with `linux_arm64`, `darwin_amd64`, or `darwin_arm64` as needed.

Build from source:

```sh
git clone git@github.com:fazaimron27/envbind.git
cd envbind
go build -o envbind ./cmd/envbind
install -Dm755 ./envbind ~/.local/bin/envbind   # optional: put it on PATH
```

Or with `go install`:

```sh
go install github.com/fazaimron27/envbind/cmd/envbind@v0.0.1
```

The examples below assume `envbind` is on your `PATH`. See
[CHANGELOG.md](CHANGELOG.md) for release notes.

## Concepts

- **Binding**: a named set of key/value pairs, for example `dev`.
- **Key**: an environment variable name matching `[A-Za-z_][A-Za-z0-9_]*`, at most 128 bytes.
- **Value**: any string without NUL, up to 8192 bytes. Quotes, spaces, `=`, and
  newlines are allowed. Max 128 keys per binding. TUI fields are single-line;
  set values with newlines from the CLI (`envbind stash NAME KEY=...`).
- **Vault**: the OS keyring where bindings live. Service name defaults to
  `envbind`.

There are two ways to use a binding:

- **Current shell** (`arm`): prints shell code for `eval` (Bash/Zsh) or
  `source` (Fish). Keys are added to the shell you are already using.
- **New process** (`deploy`, `exec`, or TUI `enter`): starts a shell or command
  with the keys injected. The keys disappear when that process exits.

## Tutorial: manage bindings in the TUI

1. Check that the keyring works:

   ```sh
   envbind vault
   ```

   Expected: exit code 0 and an empty list, or existing binding names. If it
   errors, the Secret Service daemon is missing or locked.

2. Open the TUI:

   ```sh
   envbind
   ```

   The header shows `◆ envbind` and the number of bindings. The list panel is
   titled `Vault`. An empty vault shows "Vault is empty" with a hint.

3. Create a binding. Press `n`. The editor opens with the title
   `New binding` and the cursor in the `Name` field. Type `dev`.

4. Add a key. Press `ctrl+a`. A numbered row appears with the key field
   focused. Type `API_KEY`.

5. Press `tab` to move to the value field. Type `secret-value`. The value is
   masked while you type.

6. Repeat steps 4 and 5 for more keys, for example `DB_URL` set to
   `postgres://localhost/app`.

7. Move between fields with `tab` and `shift+tab`. Fix typos by navigating back.

8. Save with `ctrl+s`. The TUI returns to the vault list and shows `dev`. If
   validation fails, a red error line names the problem and the editor stays
   open. Press `esc` to cancel without saving; if you changed anything, a
   "Discard changes?" modal asks `y` to discard or `n` to keep editing.

9. Inspect the binding. Select it with `j`/`k` and press `enter`. The `Keys`
   panel shows key names with masked values (`••••••••`), a `● 2 keys` badge,
   and the state `veiled`.

10. Peek at values. Press `r`. Values become visible, the state changes to
    `exposed`, and the panel border turns amber. Press `r` again to hide them.
    Pressing `esc` resets reveal.

11. Edit. From the detail screen press `e`. Navigate with `tab`, change fields,
    add rows with `ctrl+a`, save with `ctrl+s`.

12. Delete one key. Edit the binding, clear the key and value fields of that
    row, and save. Empty rows are skipped.

13. Delete a whole binding. From the vault list select it and press `d`. A
    danger-bordered modal asks `Burn "dev"?`. Press `y` to delete it, or `n`
    or `esc` to keep it. Deletion cannot be undone.

14. Quit with `q` or `ctrl+c`. The terminal is restored.

Pasting: bracketed paste works in the editor. Paste into a single field at a
time (name, key, or value). If mouse drag-select is swallowed by the alternate
screen, hold `Shift` while selecting, or use your terminal's copy shortcut.

### TUI key reference

| Screen | Keys |
|---|---|
| Vault list | `j`/`k` or arrows move, `enter` open, `n` stash (new), `d` burn (delete), `q` quit |
| Detail | `enter` deploy shell, `r` peek/hide, `e` edit, `esc` back, `q` quit |
| Edit | `tab` next field, `shift+tab` previous, `ctrl+a` add key, `ctrl+s` save, `esc` cancel |
| Confirm | `y` burn, `n`/`esc` keep |
| Discard changes | `y` discard, `n`/`esc` keep editing |

## Tutorial: CLI workflow

1. Store a binding:

   ```sh
   envbind stash dev API_KEY=secret-value DB_URL=postgres://localhost/app
   ```

   `stash` creates the binding or overwrites existing keys. The binding name
   must match `[A-Za-z0-9][A-Za-z0-9._-]{0,63}`.

2. List bindings:

   ```sh
   envbind vault
   ```

3. Remove one key:

   ```sh
   envbind drop dev API_KEY
   ```

4. Delete a binding:

   ```sh
   envbind burn dev
   ```

5. Run one command with the binding injected:

   ```sh
   envbind exec dev -- printenv API_KEY
   ```

   Expected: `secret-value`. The command's exit code is propagated.

6. Open a child shell carrying the binding:

   ```sh
   envbind deploy dev
   ```

   Inside the shell, `echo $API_KEY` prints the value. When you `exit`, the
   variables are gone.

## Tutorial: bind keys in your current shell

1. Bash and Zsh:

   ```sh
   eval "$(envbind arm dev)"
   ```

2. Fish:

   ```fish
   envbind arm dev | source
   ```

   Fish has no `eval "$(...)"` form; `source` reads the command output.

3. Verify:

   ```sh
   echo $API_KEY
   ```

   Expected: the stored value. `envbind` detects the shell from `$SHELL`.
   Override it with `--shell`:

   ```sh
   eval "$(envbind arm --shell /usr/bin/zsh dev)"
   ```

   POSIX shells receive `export KEY='value'`; Fish receives
   `set -gx KEY 'value'`. Values are single-quoted and escaped, including
   single quotes, backslashes, and newlines.

4. Switching bindings: `arm` only adds or overwrites variables. Keys that
   exist in the shell but are absent from the new binding stay set. Unset them
   yourself with `unset KEY` (Bash/Zsh) or `set -e KEY` (Fish), or start a
   fresh shell.

5. Startup use: do not auto-load production secrets in your rc file. If you
   load a low-risk binding at startup, guard failures:

   ```sh
   # Bash/Zsh rc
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

   Never use `eval $(...)` without quotes; word splitting breaks quoted values.

## direnv integration

direnv runs `.envrc` files in Bash and reloads the environment diff when you
enter or leave a directory. Use the `direnv` helper, which always prints POSIX
`export` syntax and ignores `config.shell` / `$SHELL`:

```sh
# project/.envrc
eval "$(envbind direnv dev)"
```

Then allow the file once:

```sh
direnv allow
```

Entering the directory binds `dev` keys; leaving removes them (direnv restores
the previous environment). `NAME` can be omitted when `default_binding` is set.

Notes:
- Do not put production bindings in `.envrc`; direnv loads them automatically
  on `cd` without a prompt. Use low-risk dev bindings.
- `envbind direnv` ignores your configured shell on purpose: direnv evaluates
  `.envrc` with Bash even when your interactive shell is Fish.
- The keyring must be unlocked when direnv runs. On headless/SSH sessions with
  no Secret Service, `direnv allow` or `cd` fails; check with `envbind vault`.
- `.envrc` contains only the binding name, not secret values.
- Optional `direnvrc` shortcut (`~/.config/direnv/direnvrc`):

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
- Debug with `direnv status` or `direnv reload` after changing `.envrc`.

## Configuration

Optional JSON file at `$XDG_CONFIG_HOME/envbind/config.json`, defaulting to
`~/.config/envbind/config.json`. Set `ENVBIND_CONFIG` to use another path.

```sh
envbind config                          # show path and effective values
envbind config init                     # write the default config.json
envbind config set default_binding dev
envbind config get default_binding
```

| Key | Default | Effect |
|---|---|---|
| `default_binding` | `""` | Binding name used when `arm`, `deploy`, or `exec` gets no `NAME` |
| `shell` | `""` | Absolute shell path override; empty uses `$SHELL`, then `/bin/sh`. Relative paths are rejected. |
| `keyring_service` | `"envbind"` | Keyring service name used to store bindings |

Changing `keyring_service` points envbind at a different keyring service;
existing bindings remain under the old service. You can edit the file by hand;
invalid JSON or invalid values make commands exit with code 1 and an error that
names the file.

With `default_binding` set:

```sh
eval "$(envbind arm)"      # Bash/Zsh
envbind arm | source       # Fish
envbind deploy
envbind exec -- printenv API_KEY
```

## Command reference

```sh
envbind                              # open the TUI
envbind vault                        # list stored bindings
envbind stash NAME KEY=VALUE...      # add or overwrite keys
envbind drop NAME KEY                # remove one key
envbind burn NAME                    # delete a binding
envbind arm [--shell PATH] [NAME]    # print shell code for the current shell
envbind direnv [NAME]                # POSIX shell code for a direnv .envrc
envbind deploy [NAME]                # open a shell carrying the binding
envbind exec [NAME] -- cmd [args...] # run one command carrying the binding
envbind config [show|init|set|get]   # manage defaults
envbind --version                    # print version
envbind --help                       # usage summary
```

`NAME` is optional on `arm`, `deploy`, and `exec` only when
`default_binding` is configured.

## Security model

- Default backend is the OS keyring. envbind writes no secret files to disk.
  It writes `config.json` (no secrets) and a per-service lock file under the
  user cache directory (`~/.cache/envbind/locks/<hashed-service>.lock`, empty,
  mode 0600) to serialize concurrent index updates; reads take a shared lock.
  Lock waits honor the store timeout and refuse symlinks.
- Names, keys, and revealed values are sanitized before TUI rendering, so
  control characters from stored data cannot emit terminal escape sequences.
- Secrets are passed to child processes through environment variables, never
  argv, so they do not show in process listings for other users.
- Environment variables are visible to processes running as the same user via
  `/proc/<pid>/environ`. This is an OS property, not an envbind bug.
- TUI values are masked until revealed. Reveal resets when leaving the detail
  screen.
- `arm` writes shell code to stdout for `eval`; treat that output as secrets
  and do not log or echo it.
- `eval` executes envbind's stdout as shell code. Use a trusted `envbind`
  binary and a safe `PATH`.
- The keyring path is covered by mock tests; integration with a live Secret
  Service depends on your desktop session.

## Accepted risks

These are known, deliberately accepted for this scope:

- Environment variables are readable by same-UID processes via `/proc/<pid>/environ`.
- Revealed values remain in terminal scrollback after leaving the detail screen.
- Keyring calls are synchronous; a hung Secret Service can block a command while
  it holds the vault lock until the OS call returns. Lock waiting itself is
  bounded by the store timeout (10s).
- Binding names are stored in the keyring index as plaintext metadata.
- Newline-containing values can only be set from the CLI; TUI fields are single-line.
- TUI save writes the whole form (last write wins against concurrent CLI edits);
  CLI `stash`/`drop` are atomic per key and merge concurrent edits.

Review policy: deep reviews stop when only accepted risks or style nits remain.
Blockers and should-fix findings are fixed; everything here is out of scope.

## Development

```sh
make test    # go test -race ./...
make lint    # go vet ./...
make build   # go build ./...
```

UI strings, docs, and code are in English.
