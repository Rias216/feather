param([string]$OutputDirectory = "$PSScriptRoot/../.qa/app-lab")
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
$directory = (Resolve-Path -LiteralPath $OutputDirectory).Path
$source = "$PSScriptRoot/fixtures/app-lab.cpp"
$version = (Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash.Substring(0,12).ToLowerInvariant()
$fixture = Join-Path $directory "app-lab-$version.exe"
& g++ -std=c++17 -municode -mwindows -static -o $fixture $source
if ($LASTEXITCODE -ne 0) { throw 'C++ fixture build failed' }
& "$PSScriptRoot/build-native.ps1"
$env:FEATHER_NATIVE_HOST = (Resolve-Path -LiteralPath "$PSScriptRoot/../bin").Path
$env:FEATHER_LAB_FIXTURE = $fixture
$env:FEATHER_LAB_ARTIFACTS = $directory
& go test ./internal/apphost -run '^TestPrivate' -v
if ($LASTEXITCODE -ne 0) { throw 'App Lab integration failed' }
