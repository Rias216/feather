param([string]$OutputDirectory = "$PSScriptRoot/../.qa/app-isolation")
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
$directory = (Resolve-Path -LiteralPath $OutputDirectory).Path
$source = Join-Path $PSScriptRoot 'fixtures/app-isolation.cpp'
$version = (Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash.Substring(0,12).ToLowerInvariant()
$probe = Join-Path $directory "app-isolation-$version.exe"
& g++ -std=c++17 -municode -mwindows -static -o $probe $source -lws2_32 -ladvapi32
if ($LASTEXITCODE -ne 0) { throw 'Isolation probe build failed' }
& "$PSScriptRoot/build-native.ps1"
$env:FEATHER_NATIVE_HOST = (Resolve-Path -LiteralPath "$PSScriptRoot/../bin").Path
$env:FEATHER_ISOLATION_PROBE = $probe
$labSource = Join-Path $PSScriptRoot 'fixtures/app-lab.cpp'
$labVersion = (Get-FileHash -LiteralPath $labSource -Algorithm SHA256).Hash.Substring(0,12).ToLowerInvariant()
$fixture = Join-Path $directory "app-lab-$labVersion.exe"
& g++ -std=c++17 -municode -mwindows -static -o $fixture $labSource
if ($LASTEXITCODE -ne 0) { throw 'App Lab fixture build failed' }
$env:FEATHER_LAB_FIXTURE = $fixture
& go test ./internal/apphost -run '^TestPrivate' -count=1 -v
if ($LASTEXITCODE -ne 0) { throw 'Private workspace validation failed' }
