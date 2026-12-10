# StreamPass Load Test (BL-032)
# Usage:
#   .\scripts\LoadTest.ps1 -BaseUrl http://127.0.0.1:8080 -Duration 20s -Rps 40

param(
    [Parameter(Mandatory = $true)]
    [string]$BaseUrl,
    [string]$Duration = "15s",
    [int]$Rps = 30,
    [string]$Email = "",
    [string]$Password = "",
    [string]$AdminKey = ""
)

$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)

$argsList = @(
    "run", "./scripts/loadtest",
    "-base", $BaseUrl,
    "-duration", $Duration,
    "-rps", "$Rps"
)
if ($Email) { $argsList += @("-email", $Email) }
if ($Password) { $argsList += @("-password", $Password) }
if ($AdminKey) { $argsList += @("-admin-key", $AdminKey) }

Write-Host "=== StreamPass LoadTest ===" -ForegroundColor Cyan
Push-Location $Root
try {
    & go @argsList
    if ($LASTEXITCODE -ne 0) { throw "loadtest failed with exit $LASTEXITCODE" }
}
finally {
    Pop-Location
}
