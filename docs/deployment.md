# Deployment

This guide sets up one registry and any number of Linux and Windows clients. It uses Tailscale for private HTTPS. Any private network with a TLS-terminating reverse proxy works the same way.

- [1. Get the binary](#1-get-the-binary)
- [2. Registry host](#2-registry-host)
- [3. Linux client](#3-linux-client)
- [4. Windows client](#4-windows-client)
- [5. Verify end to end](#5-verify-end-to-end)
- [Upgrading](#upgrading)
- [Backup and restore](#backup-and-restore)
- [Rotating tokens](#rotating-tokens)
- [Uninstalling](#uninstalling)
- [Troubleshooting](#troubleshooting)

## 1. Get the binary

Download the release asset for each machine from [Releases](https://github.com/Danielw412/skill-hub/releases):

| Platform | Asset |
| --- | --- |
| Linux x86-64 | `skillhub-linux-amd64` |
| Linux ARM64 (Raspberry Pi 4/5, Graviton) | `skillhub-linux-arm64` |
| Windows x86-64 | `skillhub-windows-amd64.exe` |
| Windows on ARM (Snapdragon) | `skillhub-windows-arm64.exe` |

Check the download against `SHA256SUMS`:

```sh
sha256sum -c --ignore-missing SHA256SUMS                       # Linux
```

```powershell
(Get-FileHash .\skillhub-windows-amd64.exe -Algorithm SHA256).Hash   # compare with SHA256SUMS
```

Install the binary in a permanent location on your `PATH`. The service entries record its absolute path.

```sh
install -m 0755 skillhub-linux-amd64 ~/.local/bin/skillhub
```

```powershell
$dir = "$env:LOCALAPPDATA\Programs\skillhub"
New-Item -ItemType Directory -Force $dir | Out-Null
Move-Item .\skillhub-windows-amd64.exe "$dir\skillhub.exe"
# Add $dir to your user PATH (Settings → System → About → Advanced system settings → Environment Variables)
```

## 2. Registry host

Choose a Linux machine that is always on. It does not need to be powerful: the registry idles at about 9 MiB RSS.

```sh
skillhub init --server
```

This creates `~/.config/skillhub/config.json` and `~/.config/skillhub/tokens.json` (mode 0600). The tokens file holds two random 256-bit tokens:

- **`read`** downloads the manifest, archives and history, and subscribes to events.
- **`write`** grants all read permissions plus publishing, deleting and rolling back.

Start the registry and a local daemon as systemd user services:

```sh
skillhub install-service serve
skillhub install-service daemon
loginctl enable-linger "$USER"     # keep user services running when you are logged out
```

`install-service` writes `~/.config/systemd/user/skillhub-<mode>.service`, then enables and starts it. Check it with `systemctl --user status skillhub-serve` and `journalctl --user -u skillhub-serve`.

The registry binds only to the loopback address `127.0.0.1:8731` and refuses any non-loopback `listen` value. Publish it to your tailnet with Tailscale Serve:

```sh
tailscale serve --bg --https=8731 http://127.0.0.1:8731
tailscale serve status
```

Requirements and notes:

- [Enable HTTPS certificates](https://tailscale.com/kb/1153/enabling-https) for the tailnet.
- Make sure your ACLs or grants let client devices reach that port.
- Pick any free HTTPS port. A dedicated port leaves existing Serve routes untouched.
- The client URL is `https://<machine>.<tailnet>.ts.net:<port>`.
- To change the backend port, edit `listen` and the local client's `url` together in `config.json`, then restart both services.

Check the endpoint from another tailnet device. An unauthenticated request should be rejected:

```sh
curl -s -o /dev/null -w '%{http_code}\n' https://<machine>.<tailnet>.ts.net:8731/v1/manifest   # 401
```

### Without Tailscale

Put any HTTPS reverse proxy (Caddy, nginx and so on) in front of `127.0.0.1:8731`. The proxy must not buffer `GET /v1/events`, because it is a long-lived Server-Sent Events stream. Its idle timeout should be longer than 30 seconds, which is the keepalive interval. In nginx, set `proxy_buffering off;` and `proxy_read_timeout 120s;` for that location. Clients reject plain HTTP to any host other than localhost.

## 3. Linux client

Run these commands as the user who runs your AI providers:

```sh
export SKILLHUB_WRITE_TOKEN='<write token>'   # or SKILLHUB_READ_TOKEN for receive-only
skillhub init https://<machine>.<tailnet>.ts.net:8731
unset SKILLHUB_WRITE_TOKEN
skillhub sync
skillhub install-service daemon
skillhub doctor
```

`init` copies the token from the environment into a private `tokens.json`. Avoid typing the token where shell history records it: read it from a file or a password manager. `sync` installs the current skills immediately. `install-service daemon` keeps them current from then on. `doctor` should report `"problems": null` and matching local and server revisions.

## 4. Windows client

Open PowerShell **as your normal user**, not as Administrator, because the provider directories belong to your profile.

```powershell
$env:SKILLHUB_WRITE_TOKEN = (Get-Content -Raw "$env:USERPROFILE\skillhub-token.txt").Trim()
skillhub init https://<machine>.<tailnet>.ts.net:8731
Remove-Item Env:SKILLHUB_WRITE_TOKEN
Remove-Item "$env:USERPROFILE\skillhub-token.txt"
skillhub sync
skillhub install-service daemon
Start-Process skillhub -ArgumentList daemon -WindowStyle Hidden
skillhub doctor
```

- Configuration is stored in `%AppData%\skillhub\`, which your user profile's ACL protects.
- `install-service daemon` adds the value `SkillHub-daemon` under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`. The daemon therefore starts at every sign-in without administrator rights. `Start-Process` starts it now, without signing out.
- Skills are exposed through **directory junctions**, which need no administrator rights or Developer Mode. Check one:

  ```powershell
  Get-Item -Force "$env:USERPROFILE\.agents\skills\skill-creator" | Select-Object LinkType, Target
  # LinkType: Junction
  ```

- Junctions work only on local NTFS volumes. For a provider directory on a network share, register it with `--copy`. See [providers](providers.md).

## 5. Verify end to end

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

Releases keep the on-disk formats compatible. To upgrade, replace the binary and restart the services.

**Linux**

```sh
install -m 0755 skillhub-linux-amd64 ~/.local/bin/.skillhub.new
mv -f ~/.local/bin/.skillhub.new ~/.local/bin/skillhub
systemctl --user restart skillhub-daemon      # and skillhub-serve on the registry host
skillhub version
```

**Windows**

```powershell
Get-Process skillhub -ErrorAction SilentlyContinue | Stop-Process
Copy-Item .\skillhub-windows-amd64.exe "$env:LOCALAPPDATA\Programs\skillhub\skillhub.exe" -Force
Start-Process skillhub -ArgumentList daemon -WindowStyle Hidden
```

Clients and the registry may run different versions while you upgrade. The `/v1` API is stable.

## Backup and restore

On the registry host, back up these files:

- `~/.config/skillhub/registry/`, which holds the catalog and all archives.
- `~/.config/skillhub/tokens.json`. Treat this backup as a secret.

Stop `skillhub-serve` while you copy, or use a filesystem snapshot, so the catalog and archives stay consistent. To restore, put both back in a fresh home and start the service. Client caches need no backup, because they are rebuilt from the registry. To keep unpublished drafts, back up each machine's `staging/` directory.

## Rotating tokens

1. On the registry host, generate a new value. Run `openssl rand -hex 32`, or any random string of 32 or more characters that differs from the other token.
2. Replace `read` or `write` in `tokens.json`, keeping mode 0600.
3. `systemctl --user restart skillhub-serve`. Existing streams disconnect.
4. On each authorized client, update the same field in its `tokens.json`. A client cannot sync until it is updated, but its installed skills keep working.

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
| `provider conflicts` / `unmanaged or edited entry` | Something other than SkillHub owns `<root>/<name>`. SkillHub leaves it alone. Rename or remove it yourself if you want the managed version. |
| `unsafe directory` | The provider root or one of its parents is a symlink or junction. Configure the resolved physical path instead. |
| `overlapping provider paths` | Two configured roots are nested, or one lies inside the SkillHub home. |
| Skill installed but not in the provider's list | The provider caches its skill list. See [refresh behavior](providers.md#refresh-behavior). |
| `daemon_running: false` immediately after logon on Windows | Check the `SkillHub-daemon` Run value and that the binary path still exists. |

The daemon logs connection errors to stderr: the journal on Linux, and nowhere on Windows when started hidden. Run `skillhub daemon` in a terminal to watch them.
