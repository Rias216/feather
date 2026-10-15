<#!
.SYNOPSIS
  Safe, opt-in rotation for feather's gitignored .qa/ evidence and orphaned
  %TEMP% guide dirs. Dry-runs by default; nothing is deleted without -Apply.
  Never touches bin/feather.exe or any path outside .qa/ + TEMP feather-*.
.EXAMPLE
  powershell -File scripts/clean-qa.ps1
  # list only: shows reclaimable MB per area
.EXAMPLE
  powershell -File scripts/clean-qa.ps1 -Apply -CleanTempGuides -CleanAuditTmp
  # remove regenerable APP.md/BROWSER.md orphans (pre-fix leak)
.EXAMPLE
  powershell -File scripts/clean-qa.ps1 -Apply -KeepAgyE2E 5
  # keep 5 newest .qa/agy-e2e runs, delete older run dirs
.EXAMPLE
  powershell -File scripts/clean-qa.ps1 -Apply -PruneGoCache
  # drop the harness's .qa/go-cache copy (next build repopulates)
#>
[CmdletBinding(SupportsShouldProcess = $true)]
param(
  [switch]$Apply,
  [switch]$CleanTempGuides,
  [switch]$CleanAuditTmp,
  [int]$KeepAgyE2E = -1,
  [switch]$PruneGoCache,
  [switch]$PruneChromeModelCache
)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path -LiteralPath "$PSScriptRoot/..").Path
$qa = Join-Path $repo '.qa'
$bin = Join-Path $repo 'bin'

function Guard-NotBin([string]$p) {
  $full = [IO.Path]::GetFullPath($p)
  $binFull = [IO.Path]::GetFullPath($bin)
  if ($full -eq $binFull -or $full.StartsWith($binFull + [IO.Path]::DirectorySeparatorChar)) {
    throw "Refusing to touch bin/: $full"
  }
}

function Size-Bytes([string]$p) {
  if (!(Test-Path -LiteralPath $p)) { return 0 }
  $sum = (Get-ChildItem $p -Recurse -File -Force -ErrorAction SilentlyContinue |
    Measure-Object -Property Length -Sum).Sum
  if ($null -eq $sum) { return 0 }
  return $sum
}

function Size-MB([string]$p) {
  return [math]::Round((Size-Bytes $p) / 1MB, 1)
}

function Remove-GuideDir([string]$dir, [string]$label) {
  Guard-NotBin $dir
  $files = @(Get-ChildItem $dir -File -Force -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Name)
  # Only ever delete the known single-guide layout (APP.md or BROWSER.md).
  if ($files.Count -ne 1 -or ($files[0] -ne 'APP.md' -and $files[0] -ne 'BROWSER.md')) {
    Write-Warning "SKIP $label $dir (unexpected contents: $($files -join ','))"
    return $false
  }
  if ($Apply -and $PSCmdlet.ShouldProcess($dir, "Remove orphan guide dir")) {
    Remove-Item -LiteralPath $dir -Recurse -Force
    Write-Host "removed $dir"
  } else {
    Write-Host "would remove $dir"
  }
  return $true
}

# Default when no area flag is given: report everything, delete nothing.
$noAreaFlag = (-not $CleanTempGuides) -and (-not $CleanAuditTmp) -and
  ($KeepAgyE2E -lt 0) -and (-not $PruneGoCache) -and (-not $PruneChromeModelCache)

# 1. %TEMP% orphans (pre-fix apphost leak: one feather-app-guide-* per NewManager).
$tempDirs = @()
foreach ($pat in @('feather-app-guide-*', 'feather-guide-*')) {
  $tempDirs += @(Get-ChildItem $env:TEMP -Directory -Filter $pat -Force -ErrorAction SilentlyContinue)
}
$tempBytes = 0
foreach ($d in $tempDirs) { $tempBytes += Size-Bytes $d.FullName }
Write-Host ("TEMP feather guide orphans: {0} dirs, {1} MB" -f $tempDirs.Count, ([math]::Round($tempBytes / 1MB, 1)))
if ($CleanTempGuides) {
  foreach ($d in $tempDirs) { [void](Remove-GuideDir $d.FullName 'TEMP') }
} elseif ($noAreaFlag -and $tempDirs.Count -gt 0) {
  Write-Host "  run with -Apply -CleanTempGuides to remove them (each holds only a regenerable APP.md/BROWSER.md)"
}

# 2. .qa/audit-tmp orphans (same leak, TMPDIR redirected during audits).
$auditTmp = Join-Path $qa 'audit-tmp'
$auditDirs = @(Get-ChildItem $auditTmp -Directory -Filter 'feather-app-guide-*' -Force -ErrorAction SilentlyContinue)
Write-Host (".qa/audit-tmp orphans: {0} dirs, {1} MB" -f $auditDirs.Count, (Size-MB $auditTmp))
if ($CleanAuditTmp) {
  foreach ($d in $auditDirs) { [void](Remove-GuideDir $d.FullName 'audit-tmp') }
} elseif ($noAreaFlag -and $auditDirs.Count -gt 0) {
  Write-Host "  run with -Apply -CleanAuditTmp to remove them"
}

# 3. .qa/agy-e2e rotation (per-run bench dirs with Chrome profiles).
$agy = Join-Path $qa 'agy-e2e'
if (Test-Path -LiteralPath $agy) {
  $runs = @(Get-ChildItem $agy -Directory -Force -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending)
  Write-Host (".qa/agy-e2e: {0} runs, {1} MB total" -f $runs.Count, (Size-MB $agy))
  $runs | Select-Object -First 5 | ForEach-Object {
    Write-Host ("  keep-candidate: {0} ({1} MB)" -f $_.Name, (Size-MB $_.FullName))
  }
  if ($KeepAgyE2E -ge 0 -and $runs.Count -gt $KeepAgyE2E) {
    $drop = @($runs | Select-Object -Skip $KeepAgyE2E)
    foreach ($d in $drop) {
      Guard-NotBin $d.FullName
      if ($Apply -and $PSCmdlet.ShouldProcess($d.FullName, "Remove old agy-e2e run")) {
        Remove-Item -LiteralPath $d.FullName -Recurse -Force
        Write-Host "removed $($d.FullName)"
      } else {
        Write-Host "would remove $($d.FullName) ($((Size-MB $d.FullName)) MB)"
      }
    }
  } elseif ($noAreaFlag) {
    Write-Host "  run with -Apply -KeepAgyE2E 5 to keep the 5 newest runs"
  }
}

# 4. .qa/go-cache (harness copy; real GOCACHE is %LOCALAPPDATA%\go-build).
$goc = Join-Path $qa 'go-cache'
if (Test-Path -LiteralPath $goc) {
  Write-Host (".qa/go-cache: {0} MB (harness copy; go env GOCACHE=$(go env GOCACHE))" -f (Size-MB $goc))
  if ($PruneGoCache) {
    Guard-NotBin $goc
    if ($Apply -and $PSCmdlet.ShouldProcess($goc, "Prune .qa/go-cache")) {
      Remove-Item -LiteralPath $goc -Recurse -Force
      Write-Host "removed $goc (repopulates on next build)"
    } else {
      Write-Host "would remove $goc"
    }
  } elseif ($noAreaFlag) {
    Write-Host "  run with -Apply -PruneGoCache to drop it"
  }
}

# 5. Chrome model-store duplicates (optimization_guide_model_store per profile).
if ($PruneChromeModelCache) {
  $stores = @(Get-ChildItem $qa -Directory -Filter 'optimization_guide_model_store' -Recurse -Force -ErrorAction SilentlyContinue)
  $storeBytes = 0
  foreach ($s in $stores) { $storeBytes += Size-Bytes $s.FullName }
  Write-Host ("Chrome optimization_guide_model_store copies: {0} dirs, {1} MB" -f $stores.Count, ([math]::Round($storeBytes / 1MB, 1)))
  Write-Warning "Not deleting model stores automatically: Chrome regenerates them per profile and shared-profile dedup would break launch isolation. Delete individual .qa/<area>/<run>/profile dirs you no longer need instead."
} elseif ($noAreaFlag) {
  $stores = @(Get-ChildItem $qa -Directory -Filter 'optimization_guide_model_store' -Recurse -Force -ErrorAction SilentlyContinue)
  if ($stores.Count -gt 0) {
    $storeBytes = 0
    foreach ($s in $stores) { $storeBytes += Size-Bytes $s.FullName }
    Write-Host ("Chrome model-store duplicates: {0} dirs, {1} MB (left in place; see .qa/README.md)" -f $stores.Count, ([math]::Round($storeBytes / 1MB, 1)))
  }
}

if (-not $Apply) { Write-Host "Dry run: nothing deleted. Re-run with -Apply plus an area flag." }
