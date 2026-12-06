# SkillHub installer for Windows (PowerShell 5.1 or later, no administrator rights needed).
#
#   Client:   $env:SKILLHUB_INVITE='skh1_...'; irm https://github.com/Danielw412/skill-hub/releases/latest/download/install.ps1 | iex
#   Upgrade:  irm https://github.com/Danielw412/skill-hub/releases/latest/download/install.ps1 | iex   (or `skillhub update`)
#
# Without SKILLHUB_INVITE on an unconfigured machine, it asks for an invite.
# Environment: SKILLHUB_VERSION (tag, default latest), SKILLHUB_INSTALL_DIR
# (default %LOCALAPPDATA%\Programs\skillhub), SKILLHUB_REPO, SKILLHUB_NO_SERVICE=1,
# SKILLHUB_BINARY (install this local file instead of downloading; used by CI).

& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $repo = if ($env:SKILLHUB_REPO) { $env:SKILLHUB_REPO } else { 'Danielw412/skill-hub' }
    $tag = if ($env:SKILLHUB_VERSION) { $env:SKILLHUB_VERSION } else { 'latest' }
    $dir = if ($env:SKILLHUB_INSTALL_DIR) { $env:SKILLHUB_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\skillhub' }
    $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') { 'arm64' } else { 'amd64' }
    $asset = "skillhub-windows-$arch.exe"
    $base = if ($tag -eq 'latest') { "https://github.com/$repo/releases/latest/download" } else { "https://github.com/$repo/releases/download/$tag" }

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("skillhub-" + [guid]::NewGuid())
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        if ($env:SKILLHUB_BINARY) {
            Write-Host "Using local binary $env:SKILLHUB_BINARY"
            Copy-Item $env:SKILLHUB_BINARY (Join-Path $tmp $asset)
        } else {
            Write-Host "Downloading $asset ($tag)..."
            Invoke-WebRequest -UseBasicParsing "$base/$asset" -OutFile (Join-Path $tmp $asset)
            Invoke-WebRequest -UseBasicParsing "$base/SHA256SUMS" -OutFile (Join-Path $tmp 'SHA256SUMS')
            $want = Get-Content (Join-Path $tmp 'SHA256SUMS') |
                ForEach-Object { $f = -split $_; if ($f.Count -eq 2 -and $f[1].TrimStart('*') -eq $asset) { $f[0] } } |
                Select-Object -First 1
            if (-not $want) { throw "no checksum for $asset in the release" }
            $got = (Get-FileHash (Join-Path $tmp $asset) -Algorithm SHA256).Hash.ToLowerInvariant()
            if ($got -ne $want) { throw "checksum mismatch for $asset; nothing was installed" }
        }

        New-Item -ItemType Directory -Force -Path $dir | Out-Null
        $exe = Join-Path $dir 'skillhub.exe'
        # A running executable cannot be overwritten, but it can be renamed.
        $running = @(Get-Process skillhub -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe })
        $running | Stop-Process -Force
        if (Test-Path $exe) {
            Remove-Item "$exe.old" -Force -ErrorAction SilentlyContinue
            Move-Item $exe "$exe.old" -Force
        }
        Move-Item (Join-Path $tmp $asset) $exe
        Remove-Item "$exe.old" -Force -ErrorAction SilentlyContinue
    } finally {
        Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }
    # From here on we run skillhub.exe and check $LASTEXITCODE ourselves. Under 'Stop',
    # Windows PowerShell 5.1 turns any native stderr output into a terminating error.
    $ErrorActionPreference = 'Continue'
    Write-Host "Installed $(& $exe version) to $exe"

    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (-not (($userPath -split ';') -contains $dir)) {
        [Environment]::SetEnvironmentVariable('Path', (($userPath, $dir) | Where-Object { $_ }) -join ';', 'User')
        Write-Host "Added $dir to your user PATH (new terminals will see it)."
    }
    if (-not (($env:Path -split ';') -contains $dir)) { $env:Path = "$env:Path;$dir" }

    $noService = @()
    if ($env:SKILLHUB_NO_SERVICE -eq '1') { $noService = @('--no-service') }

    & $exe status *> $null
    if ($LASTEXITCODE -eq 0 -and -not $env:SKILLHUB_INVITE) {
        # Already configured: this run was an upgrade. Restart the background daemon.
        if ($running.Count -gt 0 -or -not $noService) {
            & $exe install-service daemon | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "could not restart the daemon (exit $LASTEXITCODE)" }
        }
        Write-Host 'SkillHub is configured; the daemon is running the new version.'
        return
    }

    $invite = $env:SKILLHUB_INVITE
    if (-not $invite) {
        $secure = Read-Host 'Paste your SkillHub invite (Enter to skip)' -AsSecureString
        $invite = [Runtime.InteropServices.Marshal]::PtrToStringAuto([Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure))
    }
    if ($invite) {
        # Pass the invite through the environment: piping text into a native program
        # is unreliable in Windows PowerShell 5.1, and arguments are visible to other processes.
        $env:SKILLHUB_INVITE = $invite
        & $exe join @noService
        $code = $LASTEXITCODE
        Remove-Item Env:SKILLHUB_INVITE -ErrorAction SilentlyContinue
        if ($code -ne 0) { throw "skillhub join failed (exit $code)" }
    } else {
        Write-Host "Next: run 'skillhub join' with an invite from your registry host ('skillhub invite')."
    }
}
