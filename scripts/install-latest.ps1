[CmdletBinding()]
param(
  [string]$InstallDir = (Join-Path $env:LOCALAPPDATA 'Programs\BluntCode'),
  # Pin a specific release (e.g. -Version 0.6.0). Empty means latest.
  [string]$Version = '',
  # Quiet mode: only errors and the final result line are printed; implies -NoLaunch.
  [switch]$Silent,
  # Additionally create a desktop shortcut next to the Start-menu one.
  [switch]$DesktopShortcut,
  # Print what would be installed and exit without changing anything.
  [switch]$WhatIf,
  # Download and authenticate the release without installing or launching it.
  [switch]$VerifyOnly,
  # Seconds to wait for a running Blunt Code to exit before refusing. Used by
  # the in-app updater, which closes the app right after launching us.
  [int]$WaitForCloseSeconds = 0,
  [switch]$NoLaunch
)

$ErrorActionPreference = 'Stop'
# Piped execution (irm | iex): silence download progress and ensure TLS 1.2 on
# older Windows builds whose .NET defaults predate it. Our own meter below
# replaces PowerShell's native progress UI, which slows transfers down badly.
$ProgressPreference = 'SilentlyContinue'
try { [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12 } catch { }
$repository = 'sanketpatel32/Blunt-code'
$script:Quiet = [bool]$Silent

function Write-Info([string]$Text, [string]$Color = 'White') {
  if (-not $script:Quiet) { Write-Host $Text -ForegroundColor $Color }
}

function Assert-SafeInstallDir([string]$Path) {
  $full = [IO.Path]::GetFullPath($Path).TrimEnd('\')
  $local = [IO.Path]::GetFullPath($env:LOCALAPPDATA).TrimEnd('\')
  if ($full -eq $local -or $full -eq [IO.Path]::GetPathRoot($full).TrimEnd('\')) {
    throw "Refusing unsafe install directory: $full"
  }
  if (Test-Path -LiteralPath $full) {
    $directory = Get-Item -LiteralPath $full -Force
    if (-not $directory.PSIsContainer -or ($directory.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
      throw 'Choose a dedicated installation directory.'
    }
    $known = @('bluntcode.exe', 'README.md', 'LICENSE', 'THIRD_PARTY_NOTICES.md', 'uninstall.ps1')
    # The installer replaces the application directory. Reject personal files
    # even when nested among the bundled guides, and never follow links.
    $guides = @('accessibility.md', 'analyzers.md', 'architecture.md', 'ARCHITECTURE_AND_FEATURES.md', 'auth-bitbucket-gcm.md', 'ci.md', 'CLI.md', 'configuration.md', 'ignoring-findings.md', 'metrics.md', 'pr-review.md', 'privacy.md', 'release-evidence.md', 'release.md')
    $entries = @(Get-ChildItem -LiteralPath $full -Force)
    if ($entries.Count -and 'bluntcode.exe' -notin $entries.Name) {
      throw 'Choose an empty folder or a Blunt Code folder without unrelated files.'
    }
    foreach ($item in $entries) {
      if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Choose an installation folder without links.' }
      if (-not $item.PSIsContainer -and $item.Name -in $known) { continue }
      if (-not $item.PSIsContainer -or $item.Name -ne 'docs') {
        throw 'Choose an empty folder or a Blunt Code folder without unrelated files.'
      }
      foreach ($guide in Get-ChildItem -LiteralPath $item.FullName -Force) {
        if ($guide.PSIsContainer -or $guide.Name -notin $guides -or ($guide.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
          throw 'Choose an empty folder or move unrelated files out of docs.'
        }
      }
    }
  }
  return $full
}

function New-ShellShortcut([string]$Executable, [string]$WorkingDirectory, [string]$ShortcutPath) {
  $shell = New-Object -ComObject WScript.Shell
  $shortcut = $shell.CreateShortcut($ShortcutPath)
  $shortcut.TargetPath = $Executable
  $shortcut.WorkingDirectory = $WorkingDirectory
  $shortcut.IconLocation = "$Executable,0"
  $shortcut.Save()
}

function New-StartMenuShortcut([string]$Executable, [string]$WorkingDirectory) {
  $programs = [Environment]::GetFolderPath('Programs')
  New-ShellShortcut -Executable $Executable -WorkingDirectory $WorkingDirectory -ShortcutPath (Join-Path $programs 'Blunt Code.lnk')
}

function New-DesktopShortcut([string]$Executable, [string]$WorkingDirectory) {
  $desktop = [Environment]::GetFolderPath('Desktop')
  New-ShellShortcut -Executable $Executable -WorkingDirectory $WorkingDirectory -ShortcutPath (Join-Path $desktop 'Blunt Code.lnk')
}

function Write-Step([int]$Number, [int]$Total, [string]$Text) {
  if ($script:Quiet) { return }
  Write-Host ''
  Write-Host "[$Number/$Total] $Text" -ForegroundColor Cyan
}

# Read version metadata without running a previously installed binary.
function Get-InstalledVersion([string]$Executable) {
  if (-not (Test-Path -LiteralPath $Executable)) { return '' }
  try {
    $out = (Get-Item -LiteralPath $Executable).VersionInfo.ProductVersion
    if ($out -match '(\d+\.\d+\.\d+)') { return $Matches[1] }
  } catch { }
  return ''
}

function Compare-Versions([string]$A, [string]$B) {
  try {
    $left = [version]$A
    $right = [version]$B
    return $left.CompareTo($right)
  } catch { return 0 }
}

# Streams $Url to disk behind a single-line progress meter. GitHub serves this
# script as application/octet-stream, so piped sessions decode it as ANSI:
# every literal printed here must stay plain ASCII.
function Save-Download([string]$Url, [string]$OutFile) {
  $request = [Net.HttpWebRequest]::Create($Url)
  $request.UserAgent = 'BluntCode-Installer'
  $response = $request.GetResponse()
  try {
    $net = $response.GetResponseStream()
    $file = [IO.File]::Open($OutFile, [IO.FileMode]::Create)
    try {
      $buffer = New-Object byte[] 65536
      $received = [long]0
      $total = [long]$response.ContentLength
      # Redraw the meter at most twice per megabyte; CI-style redirected
      # output gets one coarse line every few MB instead of carriage returns.
      $drawnAt = [long]0
      $live = -not [Console]::IsOutputRedirected
      while (($read = $net.Read($buffer, 0, $buffer.Length)) -gt 0) {
        $file.Write($buffer, 0, $read)
        $received += $read
        if ($live -and $total -ge 1048576 -and (($received - $drawnAt) -ge 131072 -or $received -eq $total)) {
          $drawnAt = $received
          $percent = [int](100 * $received / $total)
          $meter = ('  {0:N1} / {1:N1} MB ({2}%)' -f ($received / 1MB), ([Math]::Max($total, 1) / 1MB), $percent).PadRight(44)
          [Console]::Write("`r$meter")
        } elseif (-not $live -and ($received - $drawnAt) -ge 4194304) {
          $drawnAt = $received
          Write-Host ('  downloaded {0:N1} MB...' -f ($received / 1MB))
        }
      }
      if ($live) { [Console]::Write("`r" + (' ' * 60) + "`r") }
    } finally {
      $file.Dispose()
    }
  } finally {
    $response.Close()
  }
}

function Assert-Release([string]$ArchivePath, [string]$Verifier, [string]$VerifierHash) {
  if ((Get-FileHash -LiteralPath $Verifier -Algorithm SHA256).Hash -ne $VerifierHash) {
    throw 'Verifier checksum mismatch. Nothing was executed.'
  }
  & $Verifier verify -in "$ArchivePath.sha256" -sig "$ArchivePath.sha256.sig" | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'Invalid release signature. Nothing was installed.' }
  $row = [IO.File]::ReadAllText("$ArchivePath.sha256")
  $name = [regex]::Escape([IO.Path]::GetFileName($ArchivePath))
  if ($row -cnotmatch "\A([a-fA-F0-9]{64})  $name\r?\n?\z") {
    throw 'The signed checksum does not match the requested release.'
  }
  $expected = $Matches[1]
  if ((Get-FileHash -LiteralPath $ArchivePath -Algorithm SHA256).Hash -ne $expected) {
    throw 'Download checksum mismatch. Nothing was installed.'
  }
}

if ([string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) {
  throw 'LOCALAPPDATA is not available on this Windows account.'
}
$install = [IO.Path]::GetFullPath($InstallDir)
if (-not $VerifyOnly) { $install = Assert-SafeInstallDir $install }

# --- Pre-flight checks -------------------------------------------------------
if (-not [Environment]::Is64BitOperatingSystem) {
  throw 'Blunt Code publishes 64-bit (amd64) builds only; this operating system is 32-bit.'
}
$drive = New-Object IO.DriveInfo((Split-Path -Qualifier $install))
if ($drive.AvailableFreeSpace -lt 300MB) {
  throw ('Not enough free disk space on {0}: {1:N0} MB free, at least 300 MB required.' -f $drive.Name, ($drive.AvailableFreeSpace / 1MB))
}
if ($Silent) { $NoLaunch = $true }

Write-Step 1 5 'Fetching release info...'
if (-not $Version) {
  # The public latest redirect avoids the GitHub API's anonymous quota.
  $request = [Net.HttpWebRequest]::Create("https://github.com/$repository/releases/latest")
  $request.AllowAutoRedirect = $false
  $request.UserAgent = 'BluntCode-Installer'
  $response = $request.GetResponse()
  try {
    if ($response.Headers['Location'] -cnotmatch '/releases/tag/v([0-9]+\.[0-9]+\.[0-9]+)\z') {
      throw 'Could not determine the latest release tag.'
    }
    $Version = $Matches[1]
  } finally { $response.Close() }
}
if ($Version -notmatch '\A[0-9]+\.[0-9]+\.[0-9]+\z') { throw 'Expected a version such as 0.56.0.' }
$archiveName = "BluntCode-$Version-windows-amd64.zip"
$download = "https://github.com/$repository/releases/download"
# The installer is the trust root. Never obtain the verifier hash from the download.
$verifierTag = 'v0.69.1'
$verifierHash = '2DCF9787CC1BD159F3BF7D4F1C5104DF77B8AB37DADF1D2D8001A12B3206436F'

# --- Upgrade awareness -------------------------------------------------------
$executable = Join-Path $install 'bluntcode.exe'
$installedVersion = Get-InstalledVersion $executable
$actionLabel = 'Installing'
if ($installedVersion) {
  switch (Compare-Versions $installedVersion $version) {
    { $_ -lt 0 } { $actionLabel = "Upgrading $installedVersion ->" ; break }
    { $_ -eq 0 } { $actionLabel = 'Reinstalling' ; break }
    default { $actionLabel = "DOWNGRADING $installedVersion ->" }
  }
}

if ($WhatIf) {
  Write-Host 'What-if plan (nothing was changed):'
  Write-Host "  release      : $archiveName (tag v$Version)"
  Write-Host ("  install dir  : {0}" -f $install)
  Write-Host ("  action       : {0} {1}" -f $actionLabel.TrimEnd(), $version)
  Write-Host ("  shortcuts    : Start-menu{0}, launch after install: {1}" -f ($(if ($DesktopShortcut) { ' + Desktop' } else { '' })), ($(if ($NoLaunch) { 'no' } else { 'yes' })))
  return
}

Write-Step 2 5 "Downloading $archiveName"
$temporary = Join-Path ([IO.Path]::GetTempPath()) ('.bluntcode-install-' + [guid]::NewGuid())
New-Item -ItemType Directory -Path $temporary -Force | Out-Null
try {
  $archivePath = Join-Path $temporary $archiveName
  $verifier = Join-Path $temporary 'bluntcode-verify.exe'
  Save-Download "$download/$verifierTag/bluntcode-verify.exe" $verifier
  foreach ($suffix in @('.sha256.sig', '.sha256', '')) {
    Save-Download "$download/v$Version/$archiveName$suffix" "$archivePath$suffix"
  }
  Write-Step 3 5 'Verifying the release signature and SHA-256 checksum...'
  Assert-Release $archivePath $verifier $verifierHash
  if ($VerifyOnly) {
    Write-Output "Verified Blunt Code $Version"
    return
  }
  # Recheck after the download before replacing an existing directory.
  $install = Assert-SafeInstallDir $install
  Write-Step 4 5 "$actionLabel $version at $install"
  $running = Get-Process -Name 'bluntcode' -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $executable }
  foreach ($process in $running) {
    $null = $process.CloseMainWindow()
    $grace = if ($WaitForCloseSeconds -gt 0) { $WaitForCloseSeconds } else { 8 }
    if (-not $process.WaitForExit(1000 * $grace)) {
      throw 'Close Blunt Code and run the installer again.'
    }
  }

  $staging = Join-Path $temporary 'staging'
  Expand-Archive -LiteralPath $archivePath -DestinationPath $staging -Force
  $payloads = @(Get-ChildItem -LiteralPath $staging -Directory)
  $payload = @($payloads | Where-Object { Test-Path -LiteralPath (Join-Path $_.FullName 'bluntcode.exe') }) | Select-Object -First 1
  if ($null -eq $payload -or $payloads.Count -ne 1) {
    throw 'The release archive does not contain one valid Blunt Code application folder.'
  }

  $parent = Split-Path -Parent $install
  New-Item -ItemType Directory -Path $parent -Force | Out-Null
  $backup = Join-Path $parent ('.bluntcode-backup-' + [guid]::NewGuid())
  try {
    if (Test-Path -LiteralPath $install) {
      Move-Item -LiteralPath $install -Destination $backup
    }
    Move-Item -LiteralPath $payload.FullName -Destination $install
    if (Test-Path -LiteralPath $backup) {
      Remove-Item -LiteralPath $backup -Recurse -Force
    }
  } catch {
    # Rollback: restore the previous installation whenever the swap left the
    # target directory missing, so an interrupted upgrade never strands the
    # user without a working copy.
    if (-not (Test-Path -LiteralPath $install) -and (Test-Path -LiteralPath $backup)) {
      Move-Item -LiteralPath $backup -Destination $install
      Write-Warning 'Installation failed; your previous Blunt Code copy was restored.'
    }
    throw
  }

  Write-Step 5 5 'Creating shortcuts...'
  try {
    New-StartMenuShortcut -Executable $executable -WorkingDirectory $install
    if ($DesktopShortcut) {
      New-DesktopShortcut -Executable $executable -WorkingDirectory $install
    }
  } catch {
    Write-Warning "Installed Blunt Code, but could not create every shortcut: $($_.Exception.Message)"
  }

  if ($Silent) {
    Write-Output "Installed Blunt Code $version to $install"
  } else {
    Write-Host ''
    Write-Host "Installed Blunt Code $version to $install" -ForegroundColor Green
    Write-Host 'Your reports and settings stay in %LOCALAPPDATA%\BluntCode.'
    if (-not $NoLaunch) {
      Write-Host 'Launching Blunt Code...'
      Start-Process -FilePath $executable -WorkingDirectory $install -WindowStyle Hidden
    }
  }
} finally {
  if (Test-Path -LiteralPath $temporary) {
    Remove-Item -LiteralPath $temporary -Recurse -Force
  }
}
