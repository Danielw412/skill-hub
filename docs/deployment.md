# Deployment

This guide sets up one registry and any number of Linux and Windows clients. The [quick setup](#quick-setup) needs one command per machine. The [manual setup](#manual-setup) explains each step and covers proxies other than Tailscale.

- [Quick setup](#quick-setup)
- [What the installers do](#what-the-installers-do)
- [Manual setup](#manual-setup)
- [Verify end to end](#verify-end-to-end)
- [Upgrading](#upgrading)
- [Backup and restore](#backup-and-restore)
- [Rotating tokens](#rotating-tokens)
- [Uninstalling](#uninstalling)
- [Troubleshooting](#troubleshooting)

## Quick setup

**Registry host.** Use an always-on Linux machine with [Tailscale](https://tailscale.com/download) connected and [HTTPS certificates enabled](https://tailscale.com/kb/1153/enabling-https) for the tailnet.

```sh
curl -fsSL https://github.com/Danielw412/skill-hub/releases/latest/download/install.sh | sh -s -- --server
```

It ends by printing two invites with ready-made install commands. One is **read-only**, for machines that only receive skills. The other is **publisher**, for machines that may also create and publish skills.

**Linux client.** Paste the printed command:

```sh
curl -fsSL https://github.com/Danielw412/skill-hub/releases/latest/download/install.sh | sh -s -- skh1_…
```

**Windows client.** Open a normal (non-administrator) PowerShell window and paste the printed command:

```powershell
$env:SKILLHUB_INVITE='skh1_…'; irm https://github.com/Danielw412/skill-hub/releases/latest/download/install.ps1 | iex
```

That is all. To keep the invite out of shell history, leave it off, and the installer asks for it without echoing it. You can show the invites again on the registry host with `skillhub invite`, or `skillhub invite --read` or `--write` for one role.

An **invite** (`skh1_…`) is the registry's HTTPS address plus one access token, base64-encoded. It is a credential, not a one-time code: anyone holding it can connect. Share it only over a private channel. To revoke invites, [rotate the token](#rotating-tokens).

### Installer options

Set these environment variables before running either installer:

| Variable | Effect |
| --- | --- |
| `SKILLHUB_VERSION=v0.2.0` | Install a specific release instead of the latest |
| `SKILLHUB_INSTALL_DIR=…` | Install somewhere other than `~/.local/bin` or `%LOCALAPPDATA%\Programs\skillhub` |
| `SKILLHUB_NO_SERVICE=1` | Skip background services, for containers or testing |
| `SKILLHUB_REPO=owner/name` | Install from a fork's releases |

On the registry host, `--server` passes any further arguments to `skillhub setup`. For example, `sh -s -- --server --port 9000` uses another port.

## What the installers do

Both installers download the binary for your architecture from the GitHub release, check it against the release's `SHA256SUMS` and install it. Nothing else is downloaded.

On the **registry host**, `skillhub setup` then runs these steps, and it is safe to run again:

1. Creates `~/.config/skillhub` with a configuration and two random 256-bit tokens in `tokens.json` (mode 0600). The `read` token can download skills and subscribe to events. The `write` token can also publish, delete and roll back.
2. Installs and starts the systemd user units `skillhub-serve` and `skillhub-daemon`, and enables lingering so they keep running after you log out.
3. Runs `tailscale serve --bg --https=8731 http://127.0.0.1:8731` and records `https://<machine>.<tailnet>.ts.net:8731` as the public URL. The registry itself listens only on loopback.
4. Prints the invites.

If `tailscale serve` is not permitted for your user, setup prints the exact command to run once with `sudo`. Alternatively, run `sudo tailscale set --operator=$USER` once and then rerun setup.

On a **client**, `skillhub join` runs these steps:

1. Tests the invite against the registry and saves nothing if it fails.
2. Writes the configuration with the four [default providers](providers.md), and stores the token privately.
3. Downloads and installs every skill.
4. Starts background sync. Linux uses a systemd user unit. Windows uses a per-user startup entry, and the daemon also starts immediately.

Joining a machine that is already connected to the same registry just replaces its token. For example, you can upgrade a read-only machine to publisher this way. Joining a *different* registry is refused unless you pass `--home DIR`.

## Manual setup

Use these steps to see or control every step, or to use a reverse proxy instead of Tailscale.

### 1. Get the binary

Download the release asset for each machine from [Releases](https://github.com/Danielw412/skill-hub/releases):

| Platform | Asset |
| --- | --- |
| Linux x86-64 | `skillhub-linux-amd64` |
| Linux ARM64 (Raspberry Pi 4/5, Graviton) | `skillhub-linux-arm64` |
| Windows x86-64 | `skillhub-windows-amd64.exe` |
| Windows on ARM (Snapdragon) | `skillhub-windows-arm64.exe` |

Verify it with `sha256sum -c --ignore-missing SHA256SUMS` on Linux or `Get-FileHash` on Windows. Then install it in a permanent location on your `PATH` as `skillhub` or `skillhub.exe`. Service entries record that absolute path.

### 2. Registry host

```sh
skillhub setup --no-tailscale                       # tokens + services, no network exposure
skillhub invite --url https://skills.example.internal  # once your proxy serves it
```

Put any HTTPS reverse proxy (Caddy, nginx and so on) in front of `127.0.0.1:8731`. The proxy must not buffer `GET /v1/events`, because it is a long-lived Server-Sent Events stream. Its idle timeout must be longer than the 30-second keepalive. For nginx, set `proxy_buffering off;` and `proxy_read_timeout 120s;`. Clients refuse plain HTTP to any host other than localhost.

You can also skip `setup` entirely:

```sh
skillhub init --server
skillhub install-service serve
skillhub install-service daemon
loginctl enable-linger "$USER"
tailscale serve --bg --https=8731 http://127.0.0.1:8731
skillhub invite --url https://<machine>.<tailnet>.ts.net:8731
```

### 3. Clients

With a downloaded binary, `skillhub join` does everything the installer does after downloading:

```sh
skillhub join                     # paste the invite when prompted (read from stdin)
```

Without an invite, supply the token through the environment:

```sh
export SKILLHUB_WRITE_TOKEN='<token>'   # or SKILLHUB_READ_TOKEN
skillhub init https://<machine>.<tailnet>.ts.net:8731
unset SKILLHUB_WRITE_TOKEN
skillhub sync
skillhub install-service daemon
```

### Platform notes

- **Linux.** Configuration lives in `~/.config/skillhub/`. Services are systemd user units in `~/.config/systemd/user/`. Check them with `systemctl --user status skillhub-daemon` and `journalctl --user -u skillhub-daemon`.
- **Windows.** Configuration lives in `%AppData%\skillhub\`, which your profile's ACL protects. Automatic startup is the value `SkillHub-daemon` under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, which needs no administrator rights. Skills are exposed through directory junctions, which need neither administrator rights nor Developer Mode. Inspect one with `Get-Item -Force "$env:USERPROFILE\.agents\skills\skill-creator" | Select-Object LinkType, Target`. Junctions work only on local NTFS volumes, so register a provider directory on a network share with `--copy`.

## Verify end to end

1. Run `skillhub status` on two machines. Each should report `"daemon_running": true`.
2. Publish a test skill on machine A:

   ```sh
   skillhub create hello-sync "Say hello. Used to test SkillHub propagation."
   skillhub publish hello-sync
   ```

3. On machine B it should appear within a second or two, without running `sync`:

   ```sh
   skillhub list
   ls ~/.claude/skills/hello-sync
   ```

4. Delete it, using the revision that `publish` printed:

   ```sh
   skillhub delete hello-sync <revision>
   ```

To test reconnect behavior, disconnect machine B from the network, publish or delete something on A, then reconnect B. It catches up automatically.

## Upgrading

```sh
skillhub update            # or: skillhub update --check
```

`update` asks GitHub for the latest release. It downloads the asset for this platform and checks it against the release's `SHA256SUMS`. It also runs the new binary once to confirm that it works. Only then does it replace the installed executable. Afterwards it restarts the services: the systemd units on Linux, or the background daemon on Windows. Re-running the install command does the same.

Clients and the registry can run different versions during an upgrade. The `/v1` API and the on-disk formats remain compatible.

## Backup and restore

On the registry host, back up these files:

- `~/.config/skillhub/registry/`, which holds the catalog and all archives.
- `~/.config/skillhub/tokens.json`. Treat this backup as a secret.

Stop `skillhub-serve` while you copy, or use a filesystem snapshot, so the catalog and archives stay consistent. To restore, put both back in a fresh home and start the service. Client caches need no backup, because they are rebuilt from the registry. To keep unpublished drafts, back up each machine's `staging/` directory.

## Rotating tokens

1. On the registry host, generate a new value. Run `openssl rand -hex 32`, or any random string of 32 or more characters that differs from the other token.
2. Replace `read` or `write` in `tokens.json`, keeping mode 0600.
3. `systemctl --user restart skillhub-serve`. Existing streams disconnect.
4. Run `skillhub invite` to get new invites. On each machine you still trust, run `skillhub join` and paste the new invite. Old invites stop working. Until a client is updated it cannot sync, but its installed skills keep working.

## Uninstalling

To remove SkillHub from a client without touching your other skills:

1. Stop the daemon.
   - Linux: `systemctl --user disable --now skillhub-daemon && rm ~/.config/systemd/user/skillhub-daemon.service`
   - Windows: `Get-Process skillhub | Stop-Process`, then `Remove-ItemProperty HKCU:\Software\Microsoft\Windows\CurrentVersion\Run -Name SkillHub-daemon`
2. Remove SkillHub's provider entries. Set `"providers": []` in `config.json` and run `skillhub sync`. SkillHub removes only the links and copies its ownership ledger lists. It reports any it no longer recognizes rather than deleting them.
3. Delete the SkillHub home (`~/.config/skillhub` or `%AppData%\skillhub`) and the binary.

On the registry host, also disable `skillhub-serve` and remove its Serve route with `tailscale serve --https=8731 off`.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| `doctor` reports `cache is behind server` | The daemon is not running or cannot connect. Check `skillhub status`, the service logs and `tailscale status`. |
| `missing credential` | `tokens.json` is missing or lacks the needed role. A read-only client cannot publish. |
| `restrict permissions on … to 0600` | Run `chmod 600 ~/.config/skillhub/tokens.json`. |
| HTTP 401 or 403 | The wrong token, or a read token used for a write. |
| `cannot use this invite` | The registry is unreachable from this machine (check `tailscale status` and that the registry host is up), or the invite's token has been rotated. |
| `tailscale serve` failed during setup | Run `sudo tailscale set --operator=$USER` once, then `skillhub setup` again. |
| `provider conflicts` / `unmanaged or edited entry` | Something other than SkillHub owns `<root>/<name>`. SkillHub leaves it alone. Rename or remove it yourself if you want the managed version. |
| `unsafe directory` | The provider root or one of its parents is a symlink or junction. Configure the resolved physical path instead. |
| `overlapping provider paths` | Two configured roots are nested, or one lies inside the SkillHub home. |
| Skill installed but not in the provider's list | The provider caches its skill list. See [refresh behavior](providers.md#refresh-behavior). |
| `daemon_running: false` immediately after logon on Windows | Check the `SkillHub-daemon` Run value and that the binary path still exists. |

The daemon logs connection errors to stderr: the journal on Linux, and nowhere on Windows when started hidden. Run `skillhub daemon` in a terminal to watch them.
