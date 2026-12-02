<#
.SYNOPSIS
    Runs the cvenhanced local stack (infra/homelab/compose.yml) on this PC.

.DESCRIPTION
    scripts\stack.ps1 <command> [-Project cvenhanced] [-Port 8480] [-SecretsDir <folder>]

    up       creates missing database secrets (scripts\init-local-secrets.ps1), vendors the backend's
             Go modules (service/backend/scripts/vendor.sh), builds the images, starts the stack,
             waits until every service is healthy, runs the smoke test and prints the URL
    down     stops and removes the containers and networks; the database volume stays
    restart  restarts the running containers (-Service backend for one), e.g. after adding an AI key
    logs     the last 200 log lines (-Service <name> for one, -Follow to keep following)
    ps       the containers and their health
    smoke    the smoke test against the running stack (infra/homelab/tests/smoke.sh)
    reset    down and delete the data volumes, database and uploaded files (needs -Yes): the data is gone

    The project name and the port let a developer session run its own stack next to the user's:
        scripts\stack.ps1 up -Project cve-<slice> -Port 848x

    -ComposeOverride adds a second compose file (absolute path) to every command, e.g. a stand-in
    image while a service is not built yet.

    -AiFixtures <folder> runs the backend's AI gateway on the fake provider: it answers every AI call
    from the files in that folder (<task>.json, <task>.txt, <task>.error; fictional data only),
    mounted read-only (infra/homelab/compose.ai-fixtures.yml). For browser tests and demos without
    an AI key. Pass it to every command of that stack; `up` without it goes back to the real keys.

    Needs Docker Desktop and Git for Windows (Git Bash runs the .sh steps); Go on the PATH for `up`.

.EXAMPLE
    powershell -NoProfile -ExecutionPolicy Bypass -File scripts\stack.ps1 up

.EXAMPLE
    scripts\stack.ps1 up -Project cve-frontend -Port 8482 -AiFixtures service\frontend\e2e\ai-fixtures
#>
[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [ValidateSet('up', 'down', 'restart', 'logs', 'ps', 'smoke', 'reset')]
    [string]$Command = 'up',

    [ValidatePattern('^[a-z0-9][a-z0-9_-]*$')]
    [string]$Project = 'cvenhanced',

    [ValidateRange(1024, 65535)]
    [int]$Port = 8480,

    [string]$SecretsDir = (Join-Path $env:USERPROFILE '.cvenhanced-secrets\local'),

    [string]$ComposeOverride = '',

    [string]$AiFixtures = '',

    [string]$Service = '',

    [switch]$Follow,

    [switch]$Yes
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'

$repo = Split-Path -Parent $PSScriptRoot
$composeFile = Join-Path $repo 'infra\homelab\compose.yml'
$fixturesFile = Join-Path $repo 'infra\homelab\compose.ai-fixtures.yml'

function Write-Step([string]$Text) {
    Write-Host ''
    Write-Host "== $Text"
}

# Native tools (docker, bash) write their progress to stderr. Where that stream is redirected (a log
# file, a pipe, a CI or agent shell), Windows PowerShell 5.1 turns every such line into an error
# record, so a run that succeeded looked failed to its caller ($? false, "NativeCommandError" in
# the log). There the lines are passed on as plain output instead; a console keeps the tools' own
# progress display. Only a tool's exit code decides whether a step failed.
$plainNativeOutput = [Console]::IsOutputRedirected -or [Console]::IsErrorRedirected

# Runs a native command; throws when it fails.
function Invoke-Native([string]$What, [string]$Exe, [string[]]$Arguments) {
    $previous = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        if ($script:plainNativeOutput) {
            & $Exe @Arguments 2>&1 | ForEach-Object {
                if ($_ -is [System.Management.Automation.ErrorRecord]) { $_.ToString() } else { $_ }
            }
        }
        else {
            & $Exe @Arguments
        }
        $code = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $previous
    }
    if ($code -ne 0) {
        throw "$What failed (exit code $code)"
    }
}

function Find-GitBash {
    $candidates = @()
    if ($env:ProgramFiles) { $candidates += Join-Path $env:ProgramFiles 'Git\bin\bash.exe' }
    $git = Get-Command git.exe -ErrorAction SilentlyContinue
    if ($git) { $candidates += Join-Path (Split-Path -Parent (Split-Path -Parent $git.Source)) 'bin\bash.exe' }
    foreach ($candidate in $candidates) {
        if (Test-Path -LiteralPath $candidate) { return $candidate }
    }
    throw 'Git Bash was not found (C:\Program Files\Git\bin\bash.exe): install Git for Windows.'
}

function Compose([string[]]$Arguments) {
    $all = @('compose', '--project-name', $Project, '--file', $composeFile)
    if ($AiFixtures) { $all += @('--file', $fixturesFile) }
    if ($ComposeOverride) { $all += @('--file', $ComposeOverride) }
    Invoke-Native "docker compose $($Arguments[0])" 'docker' ($all + $Arguments)
}

function Assert-Docker {
    $previous = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        & docker info --format '{{.ServerVersion}}' *> $null
        $code = $LASTEXITCODE
    }
    catch {
        $code = 1
    }
    finally {
        $ErrorActionPreference = $previous
    }
    if ($code -ne 0) {
        throw 'Docker is not reachable: start Docker Desktop, wait until it says "Engine running", and try again.'
    }
}

function Test-PortFree([int]$Number) {
    if (Get-Command Get-NetTCPConnection -ErrorAction SilentlyContinue) {
        $listening = Get-NetTCPConnection -LocalPort $Number -State Listen -ErrorAction SilentlyContinue
        return -not $listening
    }
    $listener = New-Object System.Net.Sockets.TcpListener ([System.Net.IPAddress]::Loopback, $Number)
    try {
        $listener.Start()
        return $true
    }
    catch {
        return $false
    }
    finally {
        $listener.Stop()
    }
}

function Get-OwnProxy {
    $previous = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $id = & docker ps -q --filter "label=com.docker.compose.project=$Project" --filter 'label=com.docker.compose.service=proxy'
    }
    finally {
        $ErrorActionPreference = $previous
    }
    return $id
}

function Invoke-Smoke {
    $bash = Find-GitBash
    Invoke-Native 'the smoke test' $bash @('infra/homelab/tests/smoke.sh')
}

# The variables compose.yml reads. Saved and put back afterwards, so running the script inside a
# PowerShell session leaves that session's environment as it was.
$saved = @{}
function Set-StackVariable([string]$Name, [string]$Value) {
    if (-not $saved.ContainsKey($Name)) {
        $saved[$Name] = [Environment]::GetEnvironmentVariable($Name, 'Process')
    }
    [Environment]::SetEnvironmentVariable($Name, $Value, 'Process')
}

# Relative paths are taken from where the script was started.
$SecretsDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($SecretsDir)
if ($ComposeOverride) {
    $ComposeOverride = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($ComposeOverride)
}
if ($AiFixtures) {
    $AiFixtures = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($AiFixtures)
}

$failed = $false
Push-Location $repo
try {
    if ($ComposeOverride -and -not (Test-Path -LiteralPath $ComposeOverride -PathType Leaf)) {
        throw "-ComposeOverride: no such file: $ComposeOverride"
    }
    Set-StackVariable 'CVE_PROJECT' $Project
    Set-StackVariable 'CVE_PORT' ([string]$Port)
    Set-StackVariable 'CVE_SECRETS_DIR' $SecretsDir.Replace('\', '/')
    # Without the default provenance attestation an unchanged image keeps its id, so a second `up`
    # leaves running containers alone instead of recreating them.
    Set-StackVariable 'BUILDX_NO_DEFAULT_ATTESTATIONS' '1'
    Set-StackVariable 'MSYS_NO_PATHCONV' '1'
    if ($AiFixtures) {
        if (-not (Test-Path -LiteralPath $AiFixtures -PathType Container)) {
            throw "-AiFixtures: no such folder: $AiFixtures"
        }
        Set-StackVariable 'CVE_AI_FIXTURES_DIR' $AiFixtures.Replace('\', '/')
        # The smoke test then checks that the backend runs on the fake provider.
        Set-StackVariable 'CVE_AI_PROVIDER' 'fake'
    }

    switch ($Command) {
        'up' {
            Assert-Docker
            if (-not (Test-PortFree $Port) -and -not (Get-OwnProxy)) {
                throw "Port $Port on 127.0.0.1 is in use by another program. Stop it, or choose another port: scripts\stack.ps1 up -Port <port>"
            }

            Write-Step 'Secrets'
            & (Join-Path $PSScriptRoot 'init-local-secrets.ps1') -SecretsDir $SecretsDir

            $previous = $ErrorActionPreference
            $ErrorActionPreference = 'Continue'
            try {
                $commit = (& git -C $repo rev-parse --short HEAD 2> $null)
                $version = (& git -C $repo describe --tags --always --dirty 2> $null)
            }
            finally {
                $ErrorActionPreference = $previous
            }
            if (-not $commit) { $commit = 'unknown' }
            if (-not $version) { $version = 'dev' }
            Set-StackVariable 'CVE_COMMIT' ([string]$commit)
            Set-StackVariable 'CVE_VERSION' ([string]$version)

            Write-Step "Build (project $Project)"
            Compose @('build')

            Write-Step 'Start and wait until healthy'
            Compose @('up', '--detach', '--wait', '--wait-timeout', '300', '--remove-orphans')

            Write-Step 'Smoke test'
            Invoke-Smoke

            Write-Host ''
            Write-Host "CVEnhanced is running at http://localhost:$Port  (project $Project)"
        }
        'down' {
            Assert-Docker
            Compose @('down', '--remove-orphans')
        }
        'restart' {
            Assert-Docker
            $arguments = @('restart')
            if ($Service) { $arguments += $Service }
            Compose $arguments
            Compose @('up', '--detach', '--wait', '--wait-timeout', '300', '--no-build', '--no-recreate')
        }
        'logs' {
            Assert-Docker
            $arguments = @('logs', '--tail', '200')
            if ($Follow) { $arguments += '--follow' }
            if ($Service) { $arguments += $Service }
            Compose $arguments
        }
        'ps' {
            Assert-Docker
            Compose @('ps', '--all')
        }
        'smoke' {
            Assert-Docker
            Invoke-Smoke
        }
        'reset' {
            if (-not $Yes) {
                throw "reset deletes the database and the uploaded files of project $Project. Run it again with -Yes to confirm."
            }
            Assert-Docker
            Compose @('down', '--volumes', '--remove-orphans')
        }
    }
}
catch {
    Write-Host ''
    Write-Host "stack: $($_.Exception.Message)" -ForegroundColor Red
    $failed = $true
}
finally {
    foreach ($name in $saved.Keys) {
        [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process')
    }
    Pop-Location
}
if ($failed) {
    exit 1
}
# Explicit, so $LASTEXITCODE is 0 after a successful run also when the script runs in the caller's
# session (`& scripts\stack.ps1 ...`), whatever native command ran last.
exit 0
