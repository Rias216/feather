param([string]$OutputDirectory = "$PSScriptRoot/../.qa/native-verification-tests")
$ErrorActionPreference = 'Stop'
$framework = Join-Path $env:WINDIR 'Microsoft.NET/Framework64/v4.0.30319'
if (!(Test-Path -LiteralPath "$framework/csc.exe")) {
    $framework = Join-Path $env:WINDIR 'Microsoft.NET/Framework/v4.0.30319'
}
New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
$output = Join-Path (Resolve-Path -LiteralPath $OutputDirectory).Path 'native-verification-tests.exe'
$source = (Resolve-Path -LiteralPath "$PSScriptRoot/../internal/apphost/native_host.cs").Path
$tests = (Resolve-Path -LiteralPath "$PSScriptRoot/../internal/apphost/native_host_test.cs").Path
& "$framework/csc.exe" /nologo /target:exe /optimize+ /main:FeatherNativeHostTests "/out:$output" `
    "/r:$framework/WPF/UIAutomationClient.dll" `
    "/r:$framework/WPF/UIAutomationTypes.dll" `
    "/r:$framework/WPF/WindowsBase.dll" `
    "/r:$framework/System.Drawing.dll" `
    "/r:$framework/System.Web.Extensions.dll" `
    $source $tests
if ($LASTEXITCODE -ne 0) { throw 'Native verification tests failed to build' }
& $output
if ($LASTEXITCODE -ne 0) { throw 'Native verification tests failed' }
