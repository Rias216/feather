# Build Feather and its native worker first. This launches two disposable GUI
# instances with blank sidebar browsers, shells and resident native workers.
param([string]$Executable = "$PSScriptRoot/../bin/feather.exe")
$ErrorActionPreference = 'Stop'
$Executable = (Resolve-Path -LiteralPath $Executable).Path
$directory = Split-Path -Parent $Executable
$workerName = (Get-Content -Raw -LiteralPath (Join-Path $directory 'feather-native.json') | ConvertFrom-Json).executable
$worker = (Resolve-Path -LiteralPath (Join-Path $directory $workerName)).Path
$testRoot = Join-Path $PSScriptRoot ("../.qa/process-lifetime/" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $testRoot -Force | Out-Null
$testRoot = (Resolve-Path -LiteralPath $testRoot).Path
$config = Join-Path $testRoot 'config.toml'
$workerToml = $worker.Replace('\', '/')
if ($workerToml.Contains("'")) { throw 'Test worker path cannot contain a single quote' }
[IO.File]::WriteAllText($config, @"
shell = ['cmd.exe', '/c', 'pause']
[browser]
home = 'about:blank'
[[agent]]
name = 'lifetime-worker'
cmd = ['$workerToml']
"@)

function Start-TestFeather {
    $info = New-Object System.Diagnostics.ProcessStartInfo
    $info.FileName = $Executable
    $info.Arguments = '--gui shell lifetime-worker browser'
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $info.WindowStyle = [System.Diagnostics.ProcessWindowStyle]::Hidden
    $info.EnvironmentVariables['APPDATA'] = $testRoot
    $info.EnvironmentVariables['FEATHER_CONFIG'] = $config
    # Wait on the GUI itself rather than its short-lived detached launcher.
    $info.EnvironmentVariables['FEATHER_DETACHED'] = '1'
    $info.RedirectStandardError = $true
    return [System.Diagnostics.Process]::Start($info)
}

function Get-TestTree($rootId) {
    $all = @(Get-CimInstance Win32_Process)
    $ids = @([int]$rootId)
    do {
        $more = @($all | Where-Object { [int]$_.ParentProcessId -in $ids -and [int]$_.ProcessId -notin $ids })
        $ids += @($more | ForEach-Object { [int]$_.ProcessId })
    } while ($more.Count -gt 0)
    return @($all | Where-Object { [int]$_.ProcessId -in $ids })
}

function Test-ReadyTree($tree) {
    return (@($tree | Where-Object { $_.Name -eq 'msedgewebview2.exe' }).Count -ge 4 -and
        @($tree | Where-Object { $_.Name -eq 'cmd.exe' }).Count -ge 1 -and
        @($tree | Where-Object { $_.Name -eq $workerName }).Count -eq 1 -and
        @($tree | Where-Object { $_.Name -in @('chrome.exe', 'chromium.exe', 'msedge.exe') }).Count -ge 1)
}

function Assert-WebviewOwnership($process, $tree) {
    $webviews = @($tree | Where-Object { $_.Name -eq 'msedgewebview2.exe' })
    $browserRoots = @($webviews | Where-Object { $_.CommandLine -notmatch '--type=' })
    if ($browserRoots.Count -ne 1 -or [int]$browserRoots[0].ParentProcessId -ne $process.Id) {
        throw 'The WebView2 browser must be a direct child of its Feather instance'
    }
    $webviewIds = @($webviews | ForEach-Object { [int]$_.ProcessId })
    foreach ($child in $webviews) {
        if ([int]$child.ParentProcessId -ne $process.Id -and [int]$child.ParentProcessId -notin $webviewIds) {
            throw "WebView2 process $($child.ProcessId) has a parent outside its Feather WebView tree"
        }
    }
}

function Wait-TestFeather($process) {
    $deadline = [DateTime]::UtcNow.AddSeconds(30)
    do {
        $tree = @(Get-TestTree $process.Id)
        if ($process.HasExited) { throw "Feather exited: $($process.StandardError.ReadToEnd())" }
        if (Test-ReadyTree $tree) { return $tree }
        Start-Sleep -Milliseconds 100
    } while ([DateTime]::UtcNow -lt $deadline)
    $tree | Select-Object ProcessId, ParentProcessId, Name | Format-Table | Out-String | Write-Host
    throw 'Feather did not start an independently owned WebView, shell, native worker and sidebar browser'
}

Add-Type -AssemblyName System.Drawing
$iconHashes = @()
foreach ($file in @($Executable, $worker)) {
    $icon = [System.Drawing.Icon]::ExtractAssociatedIcon($file)
    $bitmap = $icon.ToBitmap()
    $stream = New-Object System.IO.MemoryStream
    $hasher = [System.Security.Cryptography.SHA256]::Create()
    try {
        $bitmap.Save($stream, [System.Drawing.Imaging.ImageFormat]::Png)
        $iconHashes += [BitConverter]::ToString($hasher.ComputeHash($stream.ToArray()))
    } finally {
        $hasher.Dispose(); $stream.Dispose(); $bitmap.Dispose(); $icon.Dispose()
    }
}
if ($iconHashes[0] -ne $iconHashes[1]) { throw 'Feather and its native helper have different embedded icons' }

$started = @()
try {
    $first = Start-TestFeather
    $started += $first
    $firstTree = @(Wait-TestFeather $first)
    $second = Start-TestFeather
    $started += $second
    $secondTree = @(Wait-TestFeather $second)
    Assert-WebviewOwnership $first $firstTree
    Assert-WebviewOwnership $second $secondTree
    # Inspect every WebView using this test's profiles, including any that
    # escaped both trees and therefore would be invisible to Get-TestTree.
    $ownedIds = @($firstTree + $secondTree | ForEach-Object { [int]$_.ProcessId })
    $escaped = @(Get-CimInstance Win32_Process -Filter "Name = 'msedgewebview2.exe'" |
        Where-Object { $_.CommandLine -like "*$testRoot*" -and [int]$_.ProcessId -notin $ownedIds })
    if ($escaped.Count) { throw 'WebView2 processes exist outside their Feather process trees' }
    if (@($firstTree + $secondTree | Where-Object { $_.Name -eq 'go.exe' }).Count) {
        throw 'A Go toolchain process is still part of the running app'
    }
    $firstTree = @(Get-TestTree $first.Id)
    # Kill only the root, exactly as End task / Terminate process would do.
    $first.Kill()
    $first.WaitForExit()
    $deadline = [DateTime]::UtcNow.AddSeconds(5)
    do {
        $remaining = @($firstTree | Where-Object { Get-Process -Id $_.ProcessId -ErrorAction SilentlyContinue })
        if (!$remaining.Count) { break }
        Start-Sleep -Milliseconds 100
    } while ([DateTime]::UtcNow -lt $deadline)
    if ($remaining.Count) { throw 'Descendants survived root termination' }
    $secondSurvivors = @($secondTree | Where-Object { Get-Process -Id $_.ProcessId -ErrorAction SilentlyContinue })
    if ($second.HasExited -or !(Test-ReadyTree $secondSurvivors)) {
        throw 'Ending the first instance destroyed processes belonging to the second'
    }
    Write-Output "PASS: WebView2 browsers are direct Feather children with all WebView processes inside their respective trees; killed all $($firstTree.Count) processes in the first instance; second instance retained its WebView, shell, native worker and sidebar browser. Embedded icons match."
} finally {
    foreach ($process in $started) {
        if (!$process.HasExited) { $process.Kill(); $process.WaitForExit() }
        $process.Dispose()
    }
}
