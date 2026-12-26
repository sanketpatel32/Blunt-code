# Exercise the standalone Windows installer without network access or user data.
$ErrorActionPreference = 'Stop'
$fixture = Join-Path ([IO.Path]::GetTempPath()) ("bc-installer-test-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $fixture | Out-Null
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
  . "$PSScriptRoot\install-latest.ps1" -WhatIf -Version 1.2.3 -Silent -InstallDir $fixture
  [IO.File]::WriteAllText((Join-Path $fixture 'personal.txt'), 'keep')
  try { Assert-SafeInstallDir $fixture; throw 'Accepted an unrelated directory' }
  catch { if ($_.Exception.Message -notmatch 'empty folder') { throw } }
  $app = Join-Path $fixture 'install'
  $guides = New-Item -ItemType Directory -Path (Join-Path $app 'docs') -Force
  [IO.File]::WriteAllText((Join-Path $app 'bluntcode.exe'), 'fixture')
  Copy-Item -Path 'docs\*.md' -Destination $guides.FullName
  $null = Assert-SafeInstallDir $app
  [IO.File]::WriteAllText((Join-Path $guides.FullName 'personal.md'), 'keep')
  try { Assert-SafeInstallDir $app; throw 'Accepted personal files in docs' }
  catch { if ($_.Exception.Message -notmatch 'unrelated files') { throw } }
  $key = Join-Path $fixture 'test.key'
  $tool = Join-Path $fixture 'verify.exe'
  $zip = Join-Path $fixture 'BluntCode-1.2.3-windows-amd64.zip'
  $public = go run ./cmd/releasesign keygen -out $key
  if ($LASTEXITCODE) { throw 'keygen failed' }
  go build -ldflags "-X bluntcode/internal/selfupdate.ReleaseSigningKey=$public" -o $tool ./cmd/releasesign
  if ($LASTEXITCODE) { throw 'build failed' }
  $hash = (Get-FileHash -LiteralPath $tool).Hash
  function New-TestSignature([string]$Name) {
    $row = (Get-FileHash -LiteralPath $zip).Hash + '  ' + $Name
    [IO.File]::WriteAllText("$zip.sha256", $row)
    & $tool sign -key $key -in "$zip.sha256" -out "$zip.sha256.sig"
    if ($LASTEXITCODE) { throw 'sign failed' }
  }
  function Assert-Rejected([string]$Expected, [string]$Pin = $hash) {
    try { Assert-Release $zip $tool $Pin }
    catch {
      if ($_.Exception.Message -match $Expected) { return }
      throw
    }
    throw "Installer accepted invalid input ($Expected)"
  }
  [IO.File]::WriteAllText($zip, 'payload')
  New-TestSignature 'other.zip'
  Assert-Rejected 'requested release'
  New-TestSignature ([IO.Path]::GetFileName($zip))
  Assert-Release $zip $tool $hash
  Assert-Rejected 'Verifier checksum' ('0' * 64)
  [IO.File]::AppendAllText($zip, 'bad')
  Assert-Rejected 'Download checksum'
  [IO.File]::AppendAllText("$zip.sha256", 'bad')
  Assert-Rejected 'signature'
  Remove-Item -LiteralPath "$zip.sha256.sig"
  Assert-Rejected 'signature|sha256.sig'
  # Finish with a successful native command so CI receives a zero exit code.
  New-TestSignature ([IO.Path]::GetFileName($zip))
  Assert-Release $zip $tool $hash
  Write-Host 'Installer verification tests passed.'
} finally {
  Pop-Location
  Remove-Item -LiteralPath $fixture -Force -Recurse
}
