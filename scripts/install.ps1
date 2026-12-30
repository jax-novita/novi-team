& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    if (-not [Environment]::Is64BitOperatingSystem) { throw '64-bit Windows required' }
    $asset = 'novi-team-windows-amd64.exe'
    $dest = $env:NVI_INSTALL_DIR
    if (-not $dest) { $dest = Join-Path $HOME '.local\bin' }
    [IO.Directory]::CreateDirectory($dest) | Out-Null
    $stage = Join-Path $dest ('.novi-team-install-' + [guid]::NewGuid().ToString('N'))
    [IO.Directory]::CreateDirectory($stage) | Out-Null
    try {
        $source = $env:NVI_RELEASE_URL
        if (-not $source) {
            $version = $env:NVI_VERSION
            if ($version -and $version -notmatch '^[A-Za-z0-9][A-Za-z0-9.+_-]*$') { throw 'Invalid release tag' }
            $authenticated = $false
            if (Get-Command gh -ErrorAction SilentlyContinue) {
                try {
                    & gh auth status --hostname github.com *> $null
                    $authenticated = $LASTEXITCODE -eq 0
                } catch { $authenticated = $false }
            }
            if (-not $authenticated) {
                $source = 'https://github.com/jax-novita/novi-team/releases/latest/download'
                if ($version) { $source = "https://github.com/jax-novita/novi-team/releases/download/$version" }
            }
        }
        if ($source) {
            $base = $null
            if (-not [Uri]::TryCreate($source.TrimEnd('/') + '/', [UriKind]::Absolute, [ref]$base) -or
                $base.UserInfo -or $base.Query -or $base.Fragment -or
                -not (($base.Scheme -eq 'https' -and $base.Host) -or ($base.Scheme -eq 'http' -and $base.IsLoopback) -or ($base.IsFile -and -not $base.IsUnc))) {
                throw 'Invalid NVI_RELEASE_URL. Use an HTTPS release directory, a loopback HTTP URL, or a local file:/// directory.'
            }
        }
        function Get-ReleaseFile([string]$item) {
            if ($source) {
                $uri = [Uri]::new($base, $item)
                $path = Join-Path $stage $item
                if ($base.IsFile) {
                    if (-not [IO.File]::Exists($uri.LocalPath)) { throw "Missing $item in the local release directory. Check NVI_RELEASE_URL." }
                    [IO.File]::Copy($uri.LocalPath, $path)
                } else {
                    try { Invoke-WebRequest -UseBasicParsing -Uri $uri -OutFile $path }
                    catch { throw "Cannot download $item. Check the release URL and version, or use authenticated gh for private releases." }
                }
            } else {
                $opts = @('release','download','--repo','jax-novita/novi-team','--dir',$stage,'--pattern',$item)
                if ($version) { $opts += $version }
                & gh @opts
                if ($LASTEXITCODE) { throw "Cannot download $item. Check gh access to the private repository." }
            }
        }
        Get-ReleaseFile 'SHA256SUMS'
        $manifest = Join-Path $stage 'SHA256SUMS'
        if (-not [IO.File]::Exists($manifest)) { throw 'Missing SHA256SUMS; refusing to install an unverified binary.' }
        $entries = [IO.File]::ReadAllLines($manifest)
        # Old tags have only nvi-* assets. Never downgrade on a bad checksum or a failed download.
        if (-not ($entries -match '\s\*?novi-team-')) {
            $asset = 'nvi-windows-amd64.exe'
            Write-Output 'Legacy release: use novi-team in place of nvi in its help text.'
        }
        $lines = @($entries -cmatch ('^[0-9a-fA-F]{64}\s+\*?' + [regex]::Escape($asset) + '$'))
        if ($lines.Count -ne 1) { throw "SHA256SUMS must have exactly one valid entry for $asset." }
        Get-ReleaseFile $asset
        $candidate = Join-Path $stage $asset
        if (-not [IO.File]::Exists($candidate)) { throw "Missing $asset in release." }
        $hasher = [Security.Cryptography.SHA256]::Create()
        try {
            $stream = [IO.File]::OpenRead($candidate)
            try { $sha = [BitConverter]::ToString($hasher.ComputeHash($stream)).Replace('-', '') }
            finally { $stream.Dispose() }
        } finally { $hasher.Dispose() }
        if (($lines[0] -split '\s+')[0] -ne $sha) { throw 'novi-team SHA-256 mismatch; previous installation preserved.' }
        $target = Join-Path $dest 'novi-team.exe'
        if ([IO.File]::Exists($target)) { [IO.File]::Replace($candidate, $target, (Join-Path $stage 'previous.exe')) }
        else { [IO.File]::Move($candidate, $target) }
        & $target --version
        if ($LASTEXITCODE) { throw 'novi-team execution failed' }
        # Older handoffs explicitly set the old public URL, then run nvi login.
        $legacy = Join-Path $dest 'nvi.exe'
        if ($source -eq 'https://github.com/jax-novita/nvi/releases/latest/download' -and
            -not (Test-Path -LiteralPath $legacy) -and -not (Get-Command nvi -ErrorAction SilentlyContinue)) {
            [IO.File]::Copy($target, $legacy)
        }
        Write-Output "Installed in $dest. Add it to PATH if necessary."
    } finally {
        Remove-Item -LiteralPath $stage -Recurse -Force
    }
}
