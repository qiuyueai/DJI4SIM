param(
    [Parameter(Position = 0)]
    [ValidateSet('start', 'stop', 'restart', 'status', 'logs', 'open', 'install-autostart', 'uninstall-autostart', 'help')]
    [string]$Command = 'status',
    [switch]$NoOpen,
    [switch]$Follow
)

$ErrorActionPreference = 'Stop'
try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}

$ScriptPath = [System.IO.Path]::GetFullPath($PSCommandPath)
$InstallDir = Split-Path -Parent $ScriptPath
$BinDir = Join-Path $InstallDir 'bin'
$CloudExe = Join-Path $BinDir 'dji4sim-cloud.exe'
$AgentExe = Join-Path $BinDir 'dji4sim-agent.exe'
$CloudDir = Join-Path $env:ProgramData 'DJI4SIM\cloud'
$ServerConfig = Join-Path $CloudDir 'server.json'
$AgentConfig = Join-Path $CloudDir 'agent.json'
$CloudLog = Join-Path $CloudDir 'cloud.log'
$AgentLog = Join-Path $CloudDir 'agent.log'
$ServerTaskName = 'DJI4SIMCloud'
$AgentTaskName = 'DJI4SIMAgent'

function Ensure-CloudFiles {
    foreach ($path in @($CloudExe, $AgentExe, $ServerConfig, $AgentConfig)) {
        if (-not (Test-Path -LiteralPath $path)) {
            throw "Required cloud file is missing: $path"
        }
    }
}

function Get-CloudConfig {
    if (-not (Test-Path -LiteralPath $ServerConfig)) {
        throw "Cloud server config not found: $ServerConfig"
    }
    return Get-Content -LiteralPath $ServerConfig -Raw -Encoding UTF8 | ConvertFrom-Json
}

function Get-ConsoleBaseUrl {
    $config = Get-CloudConfig
    $listen = [string]$config.listen
    $lastColon = $listen.LastIndexOf(':')
    if ($lastColon -lt 0) {
        throw "Invalid listen address in server config: $listen"
    }
    $hostName = $listen.Substring(0, $lastColon).Trim('[').Trim(']')
    $port = $listen.Substring($lastColon + 1)
    if ([string]::IsNullOrWhiteSpace($hostName) -or $hostName -eq '0.0.0.0' -or $hostName -eq '::') {
        $hostName = '127.0.0.1'
    }
    $scheme = 'http'
    if ($config.tls_cert) {
        $scheme = 'https'
    }
    return ("{0}://{1}:{2}/" -f $scheme, $hostName, $port)
}

function Get-CloudHealth {
    try {
        $baseUrl = Get-ConsoleBaseUrl
        return Invoke-RestMethod -Uri ($baseUrl + 'api/health') -TimeoutSec 2 -ErrorAction Stop
    } catch {
        return $null
    }
}

function Get-CloudProcesses {
    $result = @()
    try {
        $processes = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue |
            Where-Object {
                $_.ExecutablePath -and (
                    $_.ExecutablePath -ieq $CloudExe -or
                    $_.ExecutablePath -ieq $AgentExe
                )
            }
        foreach ($process in $processes) {
            $result += [pscustomobject]@{
                ProcessId = [int]$process.ProcessId
                Name = [string]$process.Name
                Path = [string]$process.ExecutablePath
            }
        }
    } catch {}
    return $result
}

function Get-CloudTask {
    param([string]$Name)
    return Get-ScheduledTask -TaskName $Name -ErrorAction SilentlyContinue
}

function Wait-ServerReady {
    param([int]$TimeoutSeconds = 30)
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    while ((Get-Date) -lt $deadline) {
        $health = Get-CloudHealth
        if ($health -and $health.ok -eq $true) {
            return $true
        }
        Start-Sleep -Milliseconds 500
    }
    return $false
}

function Start-CloudServices {
    Ensure-CloudFiles
    $serverTask = Get-CloudTask -Name $ServerTaskName
    $agentTask = Get-CloudTask -Name $AgentTaskName
    if (-not $serverTask -or -not $agentTask) {
        throw "Cloud scheduled tasks are not registered. Run: dji4sim-cloud.cmd install-autostart"
    }
    if ($serverTask.State -ne 'Running') {
        Start-ScheduledTask -TaskName $ServerTaskName -ErrorAction Stop
    }
    if ($agentTask.State -ne 'Running') {
        Start-ScheduledTask -TaskName $AgentTaskName -ErrorAction Stop
    }
    if (-not (Wait-ServerReady -TimeoutSeconds 30)) {
        throw "Cloud server did not become ready. Check $CloudLog"
    }
    Write-Host "Cloud server and agent started."
    Write-Host ("Console: {0}" -f (Get-ConsoleBaseUrl))
}

function Stop-CloudServices {
    foreach ($taskName in @($ServerTaskName, $AgentTaskName)) {
        try {
            $task = Get-CloudTask -Name $taskName
            if ($task) {
                Stop-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue
            }
        } catch {}
    }
    Start-Sleep -Seconds 2
    foreach ($process in @(Get-CloudProcesses)) {
        try {
            Stop-Process -Id $process.ProcessId -Force -ErrorAction SilentlyContinue
        } catch {}
    }
    Write-Host "Cloud server and agent stopped."
}

function Show-CloudStatus {
    Write-Host "DJI4SIM Cloud"
    Write-Host ("Cloud dir : {0}" -f $CloudDir)
    foreach ($taskName in @($ServerTaskName, $AgentTaskName)) {
        $task = Get-CloudTask -Name $taskName
        if ($task) {
            Write-Host ("{0}: {1}" -f $taskName, $task.State)
        } else {
            Write-Host ("{0}: not registered" -f $taskName)
        }
    }
    $health = Get-CloudHealth
    if ($health) {
        Write-Host ("Health    : ok={0} version={1} devices={2} commands={3}" -f $health.ok, $health.version, $health.devices, $health.commands)
    } else {
        Write-Host "Health    : unreachable"
    }
    foreach ($process in @(Get-CloudProcesses)) {
        Write-Host ("Process   : {0} pid={1}" -f $process.Name, $process.ProcessId)
    }
    try {
        Write-Host ("Console   : {0}" -f (Get-ConsoleBaseUrl))
    } catch {
        Write-Host ("Console   : {0}" -f $_.Exception.Message)
    }
}

function Show-CloudLogs {
    foreach ($path in @($CloudLog, $AgentLog)) {
        Write-Host ("=== {0} ===" -f $path)
        if (Test-Path -LiteralPath $path) {
            Get-Content -LiteralPath $path -Tail 80 -Encoding UTF8 -ErrorAction SilentlyContinue
        } else {
            Write-Host "(not created yet)"
        }
    }
    if ($Follow) {
        Write-Host "Use the individual log files with Get-Content -Wait for live output."
    }
}

function Register-CloudAutostart {
    Ensure-CloudFiles
    $serverAction = New-ScheduledTaskAction -Execute $CloudExe `
        -Argument ('serve -config "{0}"' -f $ServerConfig) -WorkingDirectory $BinDir
    $agentAction = New-ScheduledTaskAction -Execute $AgentExe `
        -Argument ('-config "{0}"' -f $AgentConfig) -WorkingDirectory $BinDir
    $trigger = New-ScheduledTaskTrigger -AtStartup
    $principal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
    $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries `
        -StartWhenAvailable -MultipleInstances IgnoreNew -ExecutionTimeLimit ([TimeSpan]::Zero) `
        -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
    Register-ScheduledTask -TaskName $ServerTaskName -Action $serverAction -Trigger $trigger `
        -Principal $principal -Settings $settings -Description 'DJI4SIM Cloud server (AtStartup)' -Force | Out-Null
    Register-ScheduledTask -TaskName $AgentTaskName -Action $agentAction -Trigger $trigger `
        -Principal $principal -Settings $settings -Description 'DJI4SIM Cloud agent (AtStartup)' -Force | Out-Null
    Write-Host ("Cloud autostart tasks registered: {0}, {1}" -f $ServerTaskName, $AgentTaskName)
}

function Unregister-CloudAutostart {
    foreach ($taskName in @($ServerTaskName, $AgentTaskName)) {
        try {
            $task = Get-CloudTask -Name $taskName
            if ($task) {
                Stop-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue
                Unregister-ScheduledTask -TaskName $taskName -Confirm:$false -ErrorAction Stop
                Write-Host ("Cloud autostart task removed: {0}" -f $taskName)
            }
        } catch {
            Write-Host ("Failed to remove task {0}: {1}" -f $taskName, $_.Exception.Message)
        }
    }
}

function Open-CloudConsole {
    $url = Get-ConsoleBaseUrl
    if ($NoOpen) {
        Write-Host $url
        return
    }
    Start-Process $url
}

switch ($Command.ToLowerInvariant()) {
    'start' { Start-CloudServices }
    'stop' { Stop-CloudServices }
    'restart' {
        Stop-CloudServices
        Start-Sleep -Seconds 1
        Start-CloudServices
    }
    'status' { Show-CloudStatus }
    'logs' { Show-CloudLogs }
    'open' { Open-CloudConsole }
    'install-autostart' { Register-CloudAutostart }
    'uninstall-autostart' { Unregister-CloudAutostart }
    default {
        Write-Host 'Usage: dji4sim-cloud <start|stop|restart|status|logs|open|install-autostart|uninstall-autostart> [-NoOpen] [-Follow]'
    }
}
