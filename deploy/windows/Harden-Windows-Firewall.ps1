#Requires -RunAsAdministrator
[CmdletBinding(SupportsShouldProcess = $true)]
param(
    [int[]]$Ports = @(7575, 8090, 7890, 9090, 1053),
    [switch]$EnableFirewall,
    [switch]$SetDefaultInboundBlock,
    [switch]$Remove
)

$ErrorActionPreference = "Stop"
$rulePrefix = "DJI4SIM Block Inbound TCP"

$firewallService = Get-Service MpsSvc -ErrorAction SilentlyContinue
if (-not $firewallService -or $firewallService.Status -ne "Running") {
    if (-not $EnableFirewall) {
        throw "Windows Defender Firewall service (MpsSvc) is not running. Enable it only after confirming remote-management ports, or re-run with -EnableFirewall."
    }
    Set-Service MpsSvc -StartupType Automatic
    Start-Service MpsSvc
    Start-Sleep -Seconds 2
}

if ($Remove) {
    Get-NetFirewallRule -ErrorAction SilentlyContinue |
        Where-Object { $_.DisplayName -like "$rulePrefix *" } |
        Remove-NetFirewallRule
    Write-Host "Removed DJI4SIM inbound block rules."
    return
}

foreach ($port in $Ports) {
    $name = "$rulePrefix $port"
    Get-NetFirewallRule -DisplayName $name -ErrorAction SilentlyContinue | Remove-NetFirewallRule
    if ($PSCmdlet.ShouldProcess($name, "Create inbound block rule")) {
        New-NetFirewallRule `
            -DisplayName $name `
            -Direction Inbound `
            -Action Block `
            -Protocol TCP `
            -LocalPort $port `
            -Profile Any `
            -Enabled True | Out-Null
        Write-Host "Blocked inbound TCP/$port."
    }
}

if ($SetDefaultInboundBlock) {
    if ($PSCmdlet.ShouldProcess("Domain, Private, Public", "Set default inbound action to Block")) {
        Set-NetFirewallProfile -Profile Domain, Private, Public -DefaultInboundAction Block -DefaultOutboundAction Allow
        Write-Host "Default inbound action set to Block for all profiles."
    }
}

Write-Host "DJI4SIM firewall hardening complete. Local loopback access remains available."
Write-Host "Do not expose 7575/8090 to an untrusted network. Use -EnableFirewall and -SetDefaultInboundBlock only after checking remote access needs."
