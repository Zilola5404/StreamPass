# Generates self-signed TLS certs for local hysteria-test relay.
param([string]$Directory = (Join-Path $PSScriptRoot "..\infrastructure\hysteria-test\certs"))
$ErrorActionPreference = "Stop"
New-Item -ItemType Directory -Force -Path $Directory | Out-Null

$openssl = Get-Command openssl -ErrorAction SilentlyContinue
if (-not $openssl) {
    $gitOpenssl = "C:\Program Files\Git\usr\bin\openssl.exe"
    if (Test-Path $gitOpenssl) { $openssl = $gitOpenssl } else { throw "openssl not found" }
} else {
    $openssl = $openssl.Source
}

& $openssl req -x509 -nodes -newkey rsa:2048 `
    -keyout (Join-Path $Directory "key.pem") `
    -out (Join-Path $Directory "cert.pem") `
    -days 30 -subj "/CN=localhost" `
    -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" 2>&1 | Out-Null
if ($LASTEXITCODE -ne 0) { throw "OpenSSL failed to generate the local relay certificate" }

Write-Host "Certs written to $Directory" -ForegroundColor Green
