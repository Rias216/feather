param([string]$OutputDirectory = "$PSScriptRoot/../bin")
$ErrorActionPreference = 'Stop'
$framework = Join-Path $env:WINDIR 'Microsoft.NET/Framework64/v4.0.30319'
if (!(Test-Path -LiteralPath "$framework/csc.exe")) {
    $framework = Join-Path $env:WINDIR 'Microsoft.NET/Framework/v4.0.30319'
}
New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
$source = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../internal/apphost/native_host.cs')).Path
$desktopSource = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../internal/apphost/desktop_shell.cs')).Path
$desktopAppsSource = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../internal/apphost/desktop_apps.cs')).Path
$captureSource = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../internal/apphost/capture_pixels.cs')).Path
$captureProviderSource = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../internal/apphost/capture_source.cs')).Path
$icon = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../cmd/feather/icon.ico')).Path
# The executable embeds the app icon. Invalidate cached workers when its source,
# icon or build recipe changes, even while an older worker is still running.
$inputs = @($source, $desktopSource, $desktopAppsSource, $captureSource, $captureProviderSource, $icon, $PSCommandPath) | ForEach-Object { (Get-FileHash -LiteralPath $_ -Algorithm SHA256).Hash }
$hasher = [System.Security.Cryptography.SHA256]::Create()
try {
    $digest = $hasher.ComputeHash([System.Text.Encoding]::UTF8.GetBytes(($inputs -join "`n")))
    $version = ([BitConverter]::ToString($digest)).Replace('-', '').Substring(0,16).ToLowerInvariant()
} finally {
    $hasher.Dispose()
}
$directory = (Resolve-Path -LiteralPath $OutputDirectory).Path
$name = "feather-native-$version.exe"
$output = Join-Path $directory $name
if (!(Test-Path -LiteralPath $output)) {
& "$framework/csc.exe" /nologo /target:exe /optimize+ /unsafe+ "/out:$output" `
    "/win32icon:$icon" `
    "/r:$framework/WPF/UIAutomationClient.dll" `
    "/r:$framework/WPF/UIAutomationTypes.dll" `
    "/r:$framework/WPF/WindowsBase.dll" `
    "/r:$framework/System.Drawing.dll" `
    "/r:$framework/System.Windows.Forms.dll" `
    "/r:$framework/System.Web.Extensions.dll" $source $desktopSource $desktopAppsSource $captureSource $captureProviderSource
if ($LASTEXITCODE -ne 0) { throw 'Native automation worker build failed' }
}
# Versioned executables can be built while an earlier worker is running.
$manifest = Join-Path $directory 'feather-native.json'
$temporaryManifest = Join-Path $directory ("feather-native-" + [Guid]::NewGuid().ToString('N') + '.tmp')
[System.IO.File]::WriteAllText($temporaryManifest, (@{executable=$name} | ConvertTo-Json -Compress), [System.Text.UTF8Encoding]::new($false))
if (Test-Path -LiteralPath $manifest) {
    [System.IO.File]::Replace($temporaryManifest, $manifest, [NullString]::Value)
} else {
    [System.IO.File]::Move($temporaryManifest, $manifest)
}
Write-Output $output
