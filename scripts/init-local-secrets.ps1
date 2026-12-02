<#
.SYNOPSIS
    Creates the local stack's database and OIDC secrets if they are missing (D-25).

.DESCRIPTION
    Makes sure the secrets folder of the local stack exists and holds one file per required key:

        POSTGRES_PASSWORD    the PostgreSQL superuser (used by postgres and db-bootstrap)
        DB_OWNER_PASSWORD    the login role cvenhanced, which owns the database (backend and idp)
        OIDC_CLIENT_SECRET   confidential client secret shared between backend and idp
        SESSION_SIGNING_KEY  2048-bit RSA private key (PEM) for backend OIDC session tokens

    Existing files are never modified. Values are never printed: the script prints only the key
    names it created or kept. It never creates the AI keys (OPENAI_API_KEY, ANTHROPIC_API_KEY,
    GEMINI_API_KEY): the user adds those files.

    Run by scripts\stack.ps1 up; safe to run any number of times.

.PARAMETER SecretsDir
    The folder. Default: %USERPROFILE%\.cvenhanced-secrets\local

.EXAMPLE
    powershell -NoProfile -ExecutionPolicy Bypass -File scripts\init-local-secrets.ps1
#>
[CmdletBinding()]
param(
    [string]$SecretsDir = (Join-Path $env:USERPROFILE '.cvenhanced-secrets\local')
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'

$randomKeys = @('POSTGRES_PASSWORD', 'DB_OWNER_PASSWORD', 'OIDC_CLIENT_SECRET')
$alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'

function New-RandomValue([int]$Length) {
    # Rejection sampling keeps every character equally likely (248 = 4 * 62).
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try {
        $chars = New-Object System.Text.StringBuilder
        $buffer = New-Object byte[] 64
        while ($chars.Length -lt $Length) {
            $rng.GetBytes($buffer)
            foreach ($b in $buffer) {
                if ($b -lt 248 -and $chars.Length -lt $Length) {
                    [void]$chars.Append($alphabet[$b % 62])
                }
            }
        }
        return $chars.ToString()
    }
    finally {
        $rng.Dispose()
    }
}

function Add-DerBytes($List, [byte[]]$Items) {
    foreach ($b in $Items) {
        [void]$List.Add($b)
    }
}

function Encode-DerLength([int]$Length) {
    if ($Length -lt 128) {
        return ,( [byte[]]@([byte]$Length) )
    }
    $lenBytes = New-Object System.Collections.Generic.List[byte]
    $remaining = $Length
    while ($remaining -gt 0) {
        $lenBytes.Insert(0, [byte]($remaining -band 0xFF))
        $remaining = $remaining -shr 8
    }
    $out = New-Object System.Collections.Generic.List[byte]
    [void]$out.Add([byte](0x80 -bor $lenBytes.Count))
    Add-DerBytes $out $lenBytes.ToArray()
    return ,$out.ToArray()
}

function Encode-DerInteger([byte[]]$UnsignedBigEndian) {
    $start = 0
    while ($start -lt ($UnsignedBigEndian.Length - 1) -and $UnsignedBigEndian[$start] -eq 0) {
        $start++
    }
    $trimmedLen = $UnsignedBigEndian.Length - $start
    $needsZeroPad = $UnsignedBigEndian[$start] -ge 0x80
    $bodyLen = $trimmedLen + $(if ($needsZeroPad) { 1 } else { 0 })
    $out = New-Object System.Collections.Generic.List[byte]
    [void]$out.Add(0x02)
    Add-DerBytes $out (Encode-DerLength $bodyLen)
    if ($needsZeroPad) {
        [void]$out.Add(0x00)
    }
    for ($i = $start; $i -lt $UnsignedBigEndian.Length; $i++) {
        [void]$out.Add($UnsignedBigEndian[$i])
    }
    return ,$out.ToArray()
}

function New-RsaPrivateKeyPem {
    $rsa = New-Object System.Security.Cryptography.RSACryptoServiceProvider(2048)
    try {
        $p = $rsa.ExportParameters($true)
        $body = New-Object System.Collections.Generic.List[byte]
        Add-DerBytes $body (Encode-DerInteger ([byte[]]@(0)))
        Add-DerBytes $body (Encode-DerInteger $p.Modulus)
        Add-DerBytes $body (Encode-DerInteger $p.Exponent)
        Add-DerBytes $body (Encode-DerInteger $p.D)
        Add-DerBytes $body (Encode-DerInteger $p.P)
        Add-DerBytes $body (Encode-DerInteger $p.Q)
        Add-DerBytes $body (Encode-DerInteger $p.DP)
        Add-DerBytes $body (Encode-DerInteger $p.DQ)
        Add-DerBytes $body (Encode-DerInteger $p.InverseQ)

        $seq = New-Object System.Collections.Generic.List[byte]
        [void]$seq.Add(0x30)
        Add-DerBytes $seq (Encode-DerLength $body.Count)
        Add-DerBytes $seq $body.ToArray()

        $b64 = [Convert]::ToBase64String($seq.ToArray(), [System.Base64FormattingOptions]::InsertLineBreaks)
        return "-----BEGIN RSA PRIVATE KEY-----`n$b64`n-----END RSA PRIVATE KEY-----`n"
    }
    finally {
        $rsa.Dispose()
    }
}

if (-not (Test-Path -LiteralPath $SecretsDir -PathType Container)) {
    New-Item -ItemType Directory -Path $SecretsDir -Force | Out-Null
    Write-Host 'secrets: created the secrets folder'
}

foreach ($key in $randomKeys) {
    $file = Join-Path $SecretsDir $key
    if (Test-Path -LiteralPath $file) {
        Write-Host "secrets: kept $key"
        continue
    }
    # CreateNew never overwrites a file that appeared meanwhile; no BOM, no newline.
    $stream = [System.IO.File]::Open($file, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write)
    try {
        $bytes = [System.Text.Encoding]::ASCII.GetBytes((New-RandomValue 32))
        $stream.Write($bytes, 0, $bytes.Length)
    }
    finally {
        $stream.Dispose()
    }
    Write-Host "secrets: created $key"
}

$keyFile = Join-Path $SecretsDir 'SESSION_SIGNING_KEY'
if (Test-Path -LiteralPath $keyFile) {
    Write-Host 'secrets: kept SESSION_SIGNING_KEY'
}
else {
    $stream = [System.IO.File]::Open($keyFile, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write)
    try {
        $bytes = [System.Text.Encoding]::ASCII.GetBytes((New-RsaPrivateKeyPem))
        $stream.Write($bytes, 0, $bytes.Length)
    }
    finally {
        $stream.Dispose()
    }
    Write-Host 'secrets: created SESSION_SIGNING_KEY'
}
