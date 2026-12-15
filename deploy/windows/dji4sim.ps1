param(
    [Parameter(Position = 0)]
    [ValidateSet('start', 'stop', 'restart', 'status', 'logs', 'open', 'supervise', 'renew', 'install-autostart', 'uninstall-autostart', 'help')]
    [string]$Command = 'status',
    [switch]$NoOpen,
    [switch]$Follow
)

$ErrorActionPreference = 'Stop'
try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}

$ScriptPath = [System.IO.Path]::GetFullPath($PSCommandPath)
$InstallDir = Split-Path -Parent $ScriptPath
$ExePath = Join-Path $InstallDir 'bin\dji4sim.exe'
$DataDir = Join-Path $env:ProgramData 'DJI4SIM'
$LogDir = Join-Path $DataDir 'logs'
$RunDir = Join-Path $DataDir 'run'
$AppOut = Join-Path $LogDir 'app.out.log'
$AppErr = Join-Path $LogDir 'app.err.log'
$SupLog = Join-Path $LogDir 'supervisor.log'
$AppPidFile = Join-Path $RunDir 'app.pid'
$SupPidFile = Join-Path $RunDir 'supervisor.pid'
$StopFlag = Join-Path $RunDir 'stop.flag'
$Url = 'http://127.0.0.1:7575'
$TaskName = 'DJI4SIM'
$MutexName = 'Local\DJI4SIMSupervisor'

function Ensure-RunDirs {
    foreach ($dir in @($DataDir, $LogDir, $RunDir)) {
        if (-not (Test-Path -LiteralPath $dir)) {
            New-Item -ItemType Directory -Path $dir -Force | Out-Null
        }
    }
}

function Write-SupLog {
    param([string]$Message)
    try {
        $line = '{0} {1}' -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $Message
        Add-Content -LiteralPath $SupLog -Value $line -Encoding UTF8
    } catch {}
}

function Get-SupervisorProcesses {
    $result = @()
    try {
        $scriptPattern = [regex]::Escape($ScriptPath)
        $invocationPattern = '-File\s+"?' + $scriptPattern + '"?\s+supervise(?:\s|$)'
        $procs = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue |
            Where-Object {
                $_.Name -match '^(powershell|pwsh)\.exe$' -and
                $_.CommandLine -and
                $_.CommandLine -match $invocationPattern -and
                [int]$_.ProcessId -ne $PID
            }
        foreach ($proc in $procs) {
            $result += [pscustomobject]@{ ProcessId = [int]$proc.ProcessId; CommandLine = [string]$proc.CommandLine }
        }
    } catch {}
    return $result
}

function Get-Health {
    try {
        return Invoke-RestMethod -Uri ($Url + '/api/health') -TimeoutSec 2 -ErrorAction Stop
    } catch {
        return $null
    }
}

function Wait-AppReady {
    param(
        [int]$TimeoutSeconds = 30,
        [string]$ExpectedPort = ''
    )
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    while ((Get-Date) -lt $deadline) {
        $health = Get-Health
        if ($health -and $health.ok -eq $true) {
            if (-not $ExpectedPort -or $health.port -eq $ExpectedPort) {
                return $true
            }
        }
        Start-Sleep -Milliseconds 500
    }
    return $false
}

function Get-ATPortName {
    try {
        $devices = @(Get-PnpDevice -Class Ports -PresentOnly -ErrorAction SilentlyContinue |
            Where-Object { $_.FriendlyName -match 'Quectel USB AT Port' })
        if ($devices.Count -eq 0) {
            $devices = @(Get-PnpDevice -Class Ports -PresentOnly -ErrorAction SilentlyContinue |
                Where-Object { $_.InstanceId -match 'VID_2C7C&PID_0125&MI_02|VID_2CA3&PID_4006&MI_02' })
        }
        if ($devices.Count -gt 0) {
            $name = [string]$devices[0].FriendlyName
            if ($name -match '\((COM\d+)\)') {
                return $Matches[1]
            }
        }
    } catch {}
    return $null
}

function Test-ATPort {
    param([string]$PortName)
    if (-not $PortName) { return $false }
    $sp = $null
    try {
        $sp = New-Object System.IO.Ports.SerialPort($PortName, 115200, [System.IO.Ports.Parity]::None, 8, [System.IO.Ports.StopBits]::One)
        $sp.ReadTimeout = 500
        $sp.WriteTimeout = 500
        $sp.DtrEnable = $true
        $sp.RtsEnable = $true
        $sp.NewLine = "`r"
        $sp.Open()
        Start-Sleep -Milliseconds 150
        $sp.DiscardInBuffer()
        $sp.WriteLine('AT')
        $response = ''
        $deadline = (Get-Date).AddSeconds(2)
        while ((Get-Date) -lt $deadline) {
            if ($sp.BytesToRead -gt 0) {
                $response += $sp.ReadExisting()
                if ($response -match '\bOK\b') {
                    break
                }
            }
            Start-Sleep -Milliseconds 50
        }
        return ($response -match '\bOK\b')
    } catch {
        return $false
    } finally {
        if ($sp) {
            try { if ($sp.IsOpen) { $sp.Close() } } catch {}
            try { $sp.Dispose() } catch {}
        }
    }
}

function Find-ReadyATPort {
    $portName = Get-ATPortName
    if ($portName -and (Test-ATPort -PortName $portName)) {
        return $portName
    }
    return $null
}

function Get-DeviceSignature {
    try {
        $devices = @(Get-PnpDevice -PresentOnly -ErrorAction SilentlyContinue |
            Where-Object { $_.InstanceId -match '^USB\\VID_(2C7C|2CA3)&PID_' } |
            Sort-Object InstanceId)
        return (($devices | ForEach-Object { $_.InstanceId + '|' + $_.Status }) -join ';')
    } catch {
        return ''
    }
}

function Repair-DisabledModule {
    try {
        $devices = @(Get-PnpDevice -PresentOnly -ErrorAction SilentlyContinue |
            Where-Object { $_.InstanceId -match '^USB\\VID_(2C7C|2CA3)&PID_' -and $_.InstanceId -notmatch '&MI_' })
        foreach ($device in $devices) {
            if ($device.Status -ne 'Error') {
                continue
            }
            $problem = Get-PnpDeviceProperty -InstanceId $device.InstanceId -KeyName 'DEVPKEY_Device_ProblemCode' -ErrorAction SilentlyContinue
            if ($problem -and [int]$problem.Data -eq 22) {
                Write-SupLog ("module device is disabled; enabling {0}" -f $device.InstanceId)
                try {
                    Enable-PnpDevice -InstanceId $device.InstanceId -Confirm:$false -ErrorAction Stop
                } catch {
                    Write-SupLog ("Enable-PnpDevice failed: {0}" -f $_.Exception.Message)
                }
            }
        }
    } catch {
        Write-SupLog ("module repair check failed: {0}" -f $_.Exception.Message)
    }
}

function Reset-EcmDhcp {
    param([switch]$Force)
    try {
        $adapter = Get-NetAdapter -ErrorAction SilentlyContinue |
            Where-Object { $_.InterfaceDescription -match 'Quectel ECM' -and $_.Status -eq 'Up' } |
            Select-Object -First 1
        if (-not $adapter) {
            return
        }
        $ips = @(Get-NetIPAddress -InterfaceIndex $adapter.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue |
            Where-Object { $_.AddressState -eq 'Preferred' })
        $hasGoodIPv4 = $false
        foreach ($ip in $ips) {
            if ($ip.IPAddress -notmatch '^169\.254\.') {
                $hasGoodIPv4 = $true
            }
        }
        if ($Force -or -not $hasGoodIPv4) {
            Write-SupLog ("renew IPv4 DHCP on ECM adapter '{0}'" -f $adapter.Name)
            & ipconfig.exe /renew $adapter.Name | Out-Null
            Start-Sleep -Seconds 2
        }
    } catch {
        Write-SupLog ("ECM DHCP renew failed: {0}" -f $_.Exception.Message)
    }
}

function Stop-AppProcesses {
    Get-Process -Name 'dji4sim' -ErrorAction SilentlyContinue | ForEach-Object {
        try { Stop-Process -Id $_.Id -Force -ErrorAction Stop } catch {}
    }
}

function Open-DJI4SIMPage {
    try { Start-Process $Url | Out-Null } catch { Write-Host ("Open in browser: " + $Url) }
}

function Start-SupervisorProcess {
    Ensure-RunDirs
    $existing = @(Get-SupervisorProcesses)
    if ($existing.Count -gt 0) {
        return
    }
    if (-not (Test-Path -LiteralPath $ExePath)) {
        throw "DJI4SIM binary not found: $ExePath"
    }
    Remove-Item -LiteralPath $StopFlag -Force -ErrorAction SilentlyContinue
    $arguments = '-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File "{0}" supervise' -f $ScriptPath
    Start-Process -FilePath 'powershell.exe' -ArgumentList $arguments -WindowStyle Hidden | Out-Null
}

function Start-DJI4SIM {
    param([switch]$NoOpenPage)
    Ensure-RunDirs
    Start-SupervisorProcess
    $ready = Wait-AppReady -TimeoutSeconds 60
    $sup = @(Get-SupervisorProcesses)
    if (-not $ready) {
        Write-Host "DJI4SIM did not become ready within 60 seconds."
        Write-Host ("Supervisor running: {0}" -f ($sup.Count -gt 0))
        Write-Host "The supervisor keeps waiting for the module. Check 'dji4sim logs' and 'dji4sim status'."
        return $false
    }
    Write-Host ("DJI4SIM is running: {0}" -f $Url)
    if (-not $NoOpenPage) {
        Open-DJI4SIMPage
    }
    return $true
}

function Stop-DJI4SIM {
    Ensure-RunDirs
    Set-Content -LiteralPath $StopFlag -Value 'stop' -Encoding ASCII
    $sup = @(Get-SupervisorProcesses)
    $deadline = (Get-Date).AddSeconds(10)
    while ((Get-Date) -lt $deadline) {
        $alive = @()
        foreach ($proc in $sup) {
            if (Get-Process -Id $proc.ProcessId -ErrorAction SilentlyContinue) {
                $alive += $proc
            }
        }
        if ($alive.Count -eq 0) { break }
        Start-Sleep -Milliseconds 300
    }
    foreach ($proc in @(Get-SupervisorProcesses)) {
        try { Stop-Process -Id $proc.ProcessId -Force -ErrorAction SilentlyContinue } catch {}
    }
    Stop-AppProcesses
    Remove-Item -LiteralPath $AppPidFile, $SupPidFile, $StopFlag -Force -ErrorAction SilentlyContinue
    Write-Host "DJI4SIM stopped."
}

function Invoke-SupervisorApp {
    param([string]$PortName)
    foreach ($path in @($AppErr, $AppOut)) {
        if (Test-Path -LiteralPath $path) {
            try { Move-Item -LiteralPath $path -Destination ($path + '.prev') -Force } catch {}
        }
    }
    $arguments = @('-listen', '127.0.0.1:7575', '-port', $PortName)
    $process = Start-Process -FilePath $ExePath -ArgumentList $arguments -WorkingDirectory (Split-Path -Parent $ExePath) `
        -RedirectStandardOutput $AppOut -RedirectStandardError $AppErr -WindowStyle Hidden -PassThru
    Set-Content -LiteralPath $AppPidFile -Value $process.Id -Encoding ASCII
    return $process
}

function Invoke-Supervisor {
    Ensure-RunDirs
    $createdNew = $false
    $mutex = $null
    try {
        $mutex = [System.Threading.Mutex]::new($false, $MutexName, [ref]$createdNew)
        if (-not $mutex.WaitOne(0)) {
            exit 0
        }
    } catch {
        try { if ($mutex) { $mutex.Dispose() } } catch {}
        exit 0
    }

    $supPid = $PID
    $process = $null
    $finalCleanup = {
        param($proc)
        try {
            if ($proc -and -not $proc.HasExited) {
                Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
            }
        } catch {}
        try { Remove-Item -LiteralPath $AppPidFile, $SupPidFile -Force -ErrorAction SilentlyContinue } catch {}
    }

    try {
        Set-Content -LiteralPath $SupPidFile -Value $supPid -Encoding ASCII
        Write-SupLog ("supervisor started pid={0}" -f $supPid)
        Stop-AppProcesses

        while (-not (Test-Path -LiteralPath $StopFlag)) {
            try {
                $portName = $null
                $nextRepairAt = Get-Date
                while (-not (Test-Path -LiteralPath $StopFlag)) {
                    $portName = Find-ReadyATPort
                    if ($portName) { break }
                    if ((Get-Date) -ge $nextRepairAt) {
                        Repair-DisabledModule
                        $nextRepairAt = (Get-Date).AddSeconds(10)
                    }
                    Start-Sleep -Seconds 2
                }
                if (-not $portName) { break }

                Reset-EcmDhcp
                Write-SupLog ("starting app on {0}" -f $portName)
                $process = Invoke-SupervisorApp -PortName $portName
                if (-not (Wait-AppReady -TimeoutSeconds 45 -ExpectedPort $portName)) {
                    Write-SupLog ("app did not become ready on {0}; restarting" -f $portName)
                    if ($process -and -not $process.HasExited) {
                        Stop-Process -Id $process.Id -Force -ErrorAction SilentlyContinue
                    }
                    Start-Sleep -Seconds 2
                    continue
                }

                Write-SupLog ("app ready pid={0} port={1}" -f $process.Id, $portName)
                $signature = Get-DeviceSignature
                $healthFailures = 0
                $nextDhcpCheck = (Get-Date).AddSeconds(20)
                while (-not (Test-Path -LiteralPath $StopFlag)) {
                    Start-Sleep -Seconds 2
                    if ($process.HasExited) {
                        Write-SupLog ("app exited with code {0}" -f $process.ExitCode)
                        break
                    }
                    $health = Get-Health
                    if (-not $health -or $health.ok -ne $true) {
                        $healthFailures++
                        if ($healthFailures -ge 3) {
                            Write-SupLog "app health check failed repeatedly"
                            break
                        }
                    } else {
                        $healthFailures = 0
                        if ($health.port -ne $portName) {
                            Write-SupLog ("app AT port changed from {0} to {1}; restarting" -f $portName, $health.port)
                            break
                        }
                    }
                    $newSignature = Get-DeviceSignature
                    if ($newSignature -ne $signature) {
                        Write-SupLog "module USB composition changed; restarting app"
                        break
                    }
                    $portNow = Get-ATPortName
                    if ($portNow -and $portNow -ne $portName) {
                        Write-SupLog ("AT port moved from {0} to {1}; restarting app" -f $portName, $portNow)
                        break
                    }
                    if ((Get-Date) -ge $nextDhcpCheck) {
                        Reset-EcmDhcp
                        $nextDhcpCheck = (Get-Date).AddSeconds(20)
                    }
                }

                if ($process -and -not $process.HasExited) {
                    Stop-Process -Id $process.Id -Force -ErrorAction SilentlyContinue
                }
                Remove-Item -LiteralPath $AppPidFile -Force -ErrorAction SilentlyContinue
                $process = $null
                if (-not (Test-Path -LiteralPath $StopFlag)) {
                    Start-Sleep -Seconds 2
                }
            } catch {
                Write-SupLog ("supervisor loop error: {0}" -f $_.Exception.Message)
                try {
                    if ($process -and -not $process.HasExited) {
                        Stop-Process -Id $process.Id -Force -ErrorAction SilentlyContinue
                    }
                } catch {}
                $process = $null
                Remove-Item -LiteralPath $AppPidFile -Force -ErrorAction SilentlyContinue
                Start-Sleep -Seconds 3
            }
        }
    } finally {
        & $finalCleanup $process
        Write-SupLog "supervisor stopped"
        if ($mutex) {
            try { $mutex.ReleaseMutex() } catch {}
            try { $mutex.Dispose() } catch {}
        }
    }
}

function Show-DJI4SIMStatus {
    $sup = @(Get-SupervisorProcesses)
    $app = @(Get-Process -Name 'dji4sim' -ErrorAction SilentlyContinue)
    if ($sup.Count -gt 0) {
        Write-Host ("Supervisor : running (PID {0})" -f (($sup | ForEach-Object { $_.ProcessId }) -join ', '))
    } else {
        Write-Host "Supervisor : not running"
    }
    if ($app.Count -gt 0) {
        Write-Host ("Application: running (PID {0})" -f (($app | ForEach-Object { $_.Id }) -join ', '))
    } else {
        Write-Host "Application: not running"
    }
    Write-Host ("Web UI     : {0}" -f $Url)

    $health = Get-Health
    if ($health) {
        Write-Host ("Health     : ok={0} port={1} eSIM={2}" -f $health.ok, $health.port, $health.esim_available)
    } else {
        Write-Host "Health     : unreachable"
    }

    try {
        $modemStatus = Invoke-RestMethod -Uri ($Url + '/api/status') -TimeoutSec 8 -ErrorAction Stop
        Write-Host ("Module     : {0} / {1} / {2} dBm / reg={3}" -f $modemStatus.operator, $modemStatus.network_mode, $modemStatus.signal_dbm, $modemStatus.reg_status_text)
        Write-Host ("SIM        : inserted={0} usbnet={1} ps_attached={2}" -f $modemStatus.sim_inserted, $modemStatus.usbnet_mode, $modemStatus.ps_attached)
    } catch {
        Write-Host "Module     : status unavailable"
    }

    try {
        $net = Invoke-RestMethod -Uri ($Url + '/api/network') -TimeoutSec 12 -ErrorAction Stop
        Write-Host ("Network    : usbnet={0} usb_network={1} default={2} -> {3}" -f $net.usbnet_mode, $net.usb_network_present, $net.default_route.interface, $net.default_route.gateway)
    } catch {
        Write-Host "Network    : diagnostics unavailable"
    }

    try {
        $adapter = Get-NetAdapter -ErrorAction SilentlyContinue |
            Where-Object { $_.InterfaceDescription -match 'Quectel ECM' -and $_.Status -eq 'Up' } |
            Select-Object -First 1
        if ($adapter) {
            $ip = @(Get-NetIPAddress -InterfaceIndex $adapter.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue |
                Where-Object { $_.AddressState -eq 'Preferred' } |
                Select-Object -ExpandProperty IPAddress)
            Write-Host ("4G adapter : {0} ({1}) IPv4 {2}" -f $adapter.Name, $adapter.Status, ($ip -join ', '))
        }
    } catch {}

    try {
        $task = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
        if ($task) {
            Write-Host ("Autostart  : enabled (task state {0})" -f $task.State)
        } else {
            Write-Host "Autostart  : not registered"
        }
    } catch {
        Write-Host "Autostart  : unknown"
    }
}

function Show-DJI4SIMLogs {
    Ensure-RunDirs
    Write-Host "=== supervisor.log ==="
    if (Test-Path -LiteralPath $SupLog) {
        Get-Content -LiteralPath $SupLog -Tail 80 -Encoding UTF8 -ErrorAction SilentlyContinue
    } else {
        Write-Host "(not created yet)"
    }
    Write-Host "=== app.err.log ==="
    if (Test-Path -LiteralPath $AppErr) {
        Get-Content -LiteralPath $AppErr -Tail 80 -Encoding UTF8 -ErrorAction SilentlyContinue
    } else {
        Write-Host "(not created yet)"
    }
    if ($Follow) {
        while (Test-Path -LiteralPath $AppErr) {
            Get-Content -LiteralPath $AppErr -Tail 20 -Encoding UTF8 -Wait
            break
        }
    }
}

function Register-DJI4SIMAutostart {
    $action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument ('-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File "{0}" supervise' -f $ScriptPath)
    $trigger = New-ScheduledTaskTrigger -AtStartup
    $principal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
    $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -MultipleInstances IgnoreNew -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
    Register-ScheduledTask -TaskName $TaskName -Action $action -Trigger $trigger -Principal $principal -Settings $settings `
        -Description 'DJI4SIM local 4G module manager (AtStartup)' -Force | Out-Null
    Write-Host ("Autostart task registered: {0} (AtStartup, SYSTEM)" -f $TaskName)
}

function Unregister-DJI4SIMAutostart {
    try { Stop-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue } catch {}
    $task = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
    if ($task) {
        Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false -ErrorAction Stop
        Write-Host ("Autostart task removed: {0}" -f $TaskName)
    } else {
        Write-Host "Autostart task is not registered."
    }
}

switch ($Command.ToLowerInvariant()) {
    'supervise' { Invoke-Supervisor }
    'start' { $ok = Start-DJI4SIM -NoOpenPage:$NoOpen; if (-not $ok) { exit 1 } }
    'stop' { Stop-DJI4SIM }
    'restart' {
        Stop-DJI4SIM
        Start-Sleep -Seconds 1
        $ok = Start-DJI4SIM -NoOpenPage:$NoOpen
        if (-not $ok) { exit 1 }
    }
    'status' { Show-DJI4SIMStatus }
    'logs' { Show-DJI4SIMLogs }
    'open' { Open-DJI4SIMPage }
    'renew' { Ensure-RunDirs; Reset-EcmDhcp -Force; Write-Host "DHCP renewal requested." }
    'install-autostart' { Register-DJI4SIMAutostart }
    'uninstall-autostart' { Unregister-DJI4SIMAutostart }
    default {
        Write-Host 'Usage: dji4sim <start|stop|restart|status|logs|open|renew|install-autostart|uninstall-autostart> [-NoOpen] [-Follow]'
    }
}
