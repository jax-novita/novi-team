& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    if (-not [Environment]::Is64BitOperatingSystem) { throw '64-bit Windows required' }
    $asset = 'nvi-windows-amd64.exe'
    $dest = $env:NVI_INSTALL_DIR
    if (-not $dest) { $dest = Join-Path $HOME '.local\bin' }
    [IO.Directory]::CreateDirectory($dest) | Out-Null
    $stage = Join-Path $dest ('.nvi-install-' + [guid]::NewGuid().ToString('N'))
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
                $source = 'https://github.com/jax-novita/nvi/releases/latest/download'
                if ($version) { $source = "https://github.com/jax-novita/nvi/releases/download/$version" }
            }
        }
        if ($source) {
            $base = [Uri]($source.TrimEnd('/') + '/')
            if ($base.Scheme -ne 'https' -and -not ($base.Scheme -eq 'http' -and $base.IsLoopback) -and -not ($base.IsFile -and -not $base.IsUnc)) { throw 'Expected HTTPS or a local source' }
            foreach ($item in @('SHA256SUMS', $asset)) {
                $uri = [Uri]::new($base, $item)
                $path = Join-Path $stage $item
                if ($base.IsFile) { Copy-Item -LiteralPath $uri.LocalPath -Destination $path }
                else { Invoke-WebRequest -UseBasicParsing -Uri $uri -OutFile $path }
            }
        } else {
            $opts = @('release','download','--repo','jax-novita/nvi','--dir',$stage,'--pattern','SHA256SUMS','--pattern',$asset)
            if ($env:NVI_VERSION) { $opts += $env:NVI_VERSION }
            & gh @opts
            if ($LASTEXITCODE) { throw 'Cannot download nvi. Check gh access to the private repository.' }
        }
        $candidate = Join-Path $stage $asset
        $sha = (Get-FileHash -Algorithm SHA256 -LiteralPath $candidate).Hash
        $lines = @(Get-Content -LiteralPath (Join-Path $stage 'SHA256SUMS') | Where-Object { $_ -match '^[0-9a-fA-F]{64}\s+\*?nvi-windows-amd64\.exe$' })
        if ($lines.Count -ne 1 -or ($lines[0] -split '\s+')[0] -ne $sha) { throw 'nvi SHA-256 mismatch' }
        $target = Join-Path $dest 'nvi.exe'
        if ([IO.File]::Exists($target)) { [IO.File]::Replace($candidate, $target, (Join-Path $stage 'previous.exe')) }
        else { [IO.File]::Move($candidate, $target) }
        & $target --version
        if ($LASTEXITCODE) { throw 'nvi execution failed' }
        Write-Output "Installed in $dest. Add it to PATH if necessary."
    } finally {
        Remove-Item -LiteralPath $stage -Recurse -Force
    }
}
