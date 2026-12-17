# Installs pullwick on Windows from GitHub Releases. No Go needed.
#   irm https://github.com/Chitresh-code/pullwick/releases/latest/download/install.ps1 | iex
# Options (environment): PULLWICK_VERSION=1.2.0 (default: latest), PULLWICK_INSTALL_DIR (default: ~\.local\bin)
# Runs through `iex`, so it throws instead of calling exit (which would close the user's shell).
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

& {
    $repo = 'https://github.com/Chitresh-code/pullwick'
    $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }

    $v = $env:PULLWICK_VERSION
    if (-not $v) {
        $v = (Invoke-RestMethod 'https://api.github.com/repos/Chitresh-code/pullwick/releases/latest').tag_name.TrimStart('v')
    }
    if ($v -notmatch '^\d+\.\d+\.\d+$') { throw "pullwick install: could not determine the version to install (got '$v')" }

    $name = "pullwick_${v}_windows_$arch"
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid())
    New-Item -ItemType Directory $tmp | Out-Null
    try {
        Write-Host "Downloading pullwick $v for windows/$arch"
        Invoke-WebRequest "$repo/releases/download/v$v/$name.zip" -OutFile "$tmp\$name.zip" -UseBasicParsing
        Invoke-WebRequest "$repo/releases/download/v$v/checksums.txt" -OutFile "$tmp\checksums.txt" -UseBasicParsing

        $want = (Get-Content "$tmp\checksums.txt" | Where-Object { $_ -match "  $name\.zip$" }) -replace '\s.*$', ''
        $got = (Get-FileHash "$tmp\$name.zip" -Algorithm SHA256).Hash.ToLower()
        if (-not $want -or $got -ne $want) { throw "pullwick install: checksum mismatch for $name.zip" }

        Expand-Archive "$tmp\$name.zip" -DestinationPath $tmp
        $dir = if ($env:PULLWICK_INSTALL_DIR) { $env:PULLWICK_INSTALL_DIR } else { Join-Path $HOME '.local\bin' }
        New-Item -ItemType Directory -Force $dir | Out-Null
        Copy-Item "$tmp\$name\pullwick.exe" "$dir\pullwick.exe" -Force
        Write-Host "Installed $(& "$dir\pullwick.exe" version) to $dir\pullwick.exe"

        $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        if (($userPath -split ';') -notcontains $dir) {
            $parts = @($userPath, $dir) | Where-Object { $_ }
            [Environment]::SetEnvironmentVariable('Path', ($parts -join ';'), 'User')
            $env:Path = "$env:Path;$dir"
            Write-Host "Added $dir to your user PATH. Open a new terminal to use pullwick."
        }
    } finally {
        Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    }
}
