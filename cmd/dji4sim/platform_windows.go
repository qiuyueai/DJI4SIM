//go:build windows

package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"dji4sim/internal/modem"
	"go.bug.st/serial/enumerator"
)

// discoverWindowsATPort finds the Quectel/DJI AT serial port by USB VID/PID
// and verifies that it answers AT+CGSN.
func discoverWindowsATPort() (string, error) {
	ports, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return "", fmt.Errorf("enumerate Windows serial ports: %w", err)
	}

	type candidate struct {
		name    string
		product string
		score   int
	}
	var candidates []candidate
	for _, port := range ports {
		if port == nil {
			continue
		}
		vid := strings.ToUpper(strings.TrimSpace(port.VID))
		if vid != "2C7C" && vid != "2CA3" {
			continue
		}
		product := strings.TrimSpace(port.Product)
		upper := strings.ToUpper(product)
		score := 0
		if strings.Contains(upper, "AT") {
			score += 100
		}
		if vid == "2CA3" {
			score += 20
		}
		if strings.Contains(upper, "DM") || strings.Contains(upper, "NMEA") {
			score -= 50
		}
		candidates = append(candidates, candidate{name: port.Name, product: product, score: score})
	}
	if len(candidates) == 0 {
		return "", errors.New("no Quectel/DJI USB serial ports found; pass -port COMx explicitly")
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].name < candidates[j].name
	})

	var attempted []string
	for _, candidate := range candidates {
		attempted = append(attempted, candidate.name)
		if _, err := modem.ProbeIMEICached(candidate.name, 2*time.Second); err == nil {
			return candidate.name, nil
		}
	}
	return "", fmt.Errorf("no AT-capable port found among %s", strings.Join(attempted, ", "))
}

// runPowerShellJSON executes a PowerShell script that prints one base64-encoded
// UTF-8 JSON value. Base64 keeps localized Windows adapter names intact.
func runPowerShellJSON(script string, out any) error {
	const prefix = "[Console]::OutputEncoding=[Text.Encoding]::UTF8; " +
		"$ProgressPreference='SilentlyContinue'; $ErrorActionPreference='Stop'; "
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", prefix+script)
	stdout, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return fmt.Errorf("powershell: %w: %s", err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return fmt.Errorf("powershell: %w", err)
	}

	payload, err := decodePowerShellPayload(stdout)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return fmt.Errorf("decode PowerShell JSON: %w: %s", err, strings.TrimSpace(string(payload)))
	}
	return nil
}

func decodePowerShellPayload(out []byte) ([]byte, error) {
	text := strings.TrimSpace(strings.TrimPrefix(string(out), "\ufeff"))
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(line)
		if err != nil {
			return nil, fmt.Errorf("PowerShell returned unexpected output: %s", line)
		}
		return decoded, nil
	}
	return nil, errors.New("PowerShell returned no data")
}

func discoverWindowsNetworkInterfaces() []macNetInterface {
	const script = `
$adapters = @(Get-NetAdapter -ErrorAction SilentlyContinue | Where-Object { $_.Status -ne 'Not Present' })
$ips = @(Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue | Where-Object { $_.AddressState -ne 'Tentative' })
$rows = @()
foreach ($a in $adapters) {
    $ip = $ips | Where-Object { $_.InterfaceIndex -eq $a.ifIndex } | Select-Object -First 1
    $kind = 'other'
    $desc = [string]$a.InterfaceDescription
    if ($desc -match 'Quectel') {
        $kind = 'usb-ethernet'
    } elseif ($a.PhysicalMediaType -eq '802.3') {
        $kind = 'ethernet'
    } elseif ($desc -match 'Wi-Fi|Wireless|WLAN') {
        $kind = 'wifi'
    }
    $status = 'unknown'
    if ($a.Status -eq 'Up') {
        $status = 'active'
    } elseif ($a.Status -eq 'Disconnected' -or $a.Status -eq 'Disabled') {
        $status = 'inactive'
    }
    $rows += [pscustomobject]@{
        name = [string]$a.Name
        status = $status
        ipv4 = if ($ip) { [string]$ip.IPAddress } else { '' }
        kind = $kind
    }
}
$json = ConvertTo-Json -InputObject @($rows) -Compress -Depth 4
[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($json))
`
	var rows []macNetInterface
	if err := runPowerShellJSON(script, &rows); err != nil {
		log.Printf("list Windows network interfaces: %v", err)
		return nil
	}
	return rows
}

func discoverWindowsDefaultRoute() macDefaultRoute {
	const script = `
$route = Get-NetRoute -AddressFamily IPv4 -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue |
    Sort-Object { $_.RouteMetric + $_.InterfaceMetric } |
    Select-Object -First 1
if ($null -eq $route) {
    $obj = [pscustomobject]@{ interface = ''; gateway = '' }
} else {
    $adapter = Get-NetAdapter -InterfaceIndex $route.ifIndex -ErrorAction SilentlyContinue
    $obj = [pscustomobject]@{ interface = [string]$adapter.Name; gateway = [string]$route.NextHop }
}
$json = ConvertTo-Json -InputObject $obj -Compress -Depth 3
[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($json))
`
	var route macDefaultRoute
	if err := runPowerShellJSON(script, &route); err != nil {
		log.Printf("read Windows default route: %v", err)
		return macDefaultRoute{}
	}
	return route
}

func discoverWindowsUSBDevice() *usbDeviceStatus {
	const script = `
$devs = @(Get-PnpDevice -PresentOnly -ErrorAction SilentlyContinue | Where-Object { $_.InstanceId -match '^USB\\VID_(2C7C|2CA3)&PID_' })
if ($devs.Count -eq 0) {
    $json = '{}'
} else {
    $parent = $devs | Where-Object { $_.InstanceId -notmatch '&MI_' } | Select-Object -First 1
    if (-not $parent) { $parent = $devs[0] }
    $descriptions = @()
    foreach ($dev in $devs) {
        $prop = Get-PnpDeviceProperty -InstanceId $dev.InstanceId -KeyName 'DEVPKEY_Device_BusReportedDeviceDesc' -ErrorAction SilentlyContinue
        if ($prop -and $prop.Data) { $descriptions += [string]$prop.Data }
    }
    $desc = $descriptions | Where-Object { $_ -and $_ -notmatch '^CDC ' } | Select-Object -First 1
    if (-not $desc) { $desc = $descriptions | Select-Object -First 1 }
    $id = [string]$parent.InstanceId
    if ($id -notmatch 'VID_([0-9A-Fa-f]{4})&PID_([0-9A-Fa-f]{4})') { $id = [string]$devs[0].InstanceId }
    $idMatch = [regex]::Match($id, 'VID_([0-9A-Fa-f]{4})&PID_([0-9A-Fa-f]{4})')
    $vid = if ($idMatch.Success) { $idMatch.Groups[1].Value.ToLower() } else { '' }
    $productId = if ($idMatch.Success) { $idMatch.Groups[2].Value.ToLower() } else { '' }
    $interfaces = @()
    foreach ($dev in $devs) {
        $mi = [regex]::Match($dev.InstanceId, '&MI_([0-9A-Fa-f]{2})')
        if ($mi.Success) {
            $interfaces += [pscustomobject]@{
                number = [Convert]::ToInt32($mi.Groups[1].Value, 16)
                class = 0
                subclass = 0
                protocol = 0
                endpoints = 0
            }
        }
    }
    $mode = 'Quectel USB composition'
    $net = @(Get-NetAdapter -ErrorAction SilentlyContinue | Where-Object { $_.InterfaceDescription -match 'Quectel' })
    if ($net | Where-Object { $_.InterfaceDescription -match 'ECM' }) {
        $mode = 'ECM network mode'
    } elseif ($net -and $net.Count -gt 0) {
        $mode = 'NDIS/QMI network mode'
    }
    $vendor = if ($vid -eq '2ca3') { 'Baiwang/DJI' } else { 'Quectel' }
    $product = if ($desc) { $desc } elseif ($parent) { [string]$parent.FriendlyName } else { 'Quectel 4G module' }
    $obj = [pscustomobject]@{
        product = $product
        vendor = $vendor
        vendor_id = $vid
        product_id = $productId
        location_id = ''
        speed = ''
        mode = $mode
        interfaces = @($interfaces)
    }
    $json = ConvertTo-Json -InputObject $obj -Compress -Depth 5
}
[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($json))
`
	var device usbDeviceStatus
	if err := runPowerShellJSON(script, &device); err != nil {
		log.Printf("read Windows USB device: %v", err)
		return nil
	}
	if device.VendorID == "" && device.ProductID == "" {
		return nil
	}
	sort.SliceStable(device.Interfaces, func(i, j int) bool {
		return device.Interfaces[i].Number < device.Interfaces[j].Number
	})
	return &device
}

var qgdcntPattern = regexp.MustCompile(`\+QGDCNT:\s*(\d+)\s*,\s*(\d+)`)

// readQGDCNT returns module-side (transmitted, received) byte counters. On this
// platform the ECM adapter's NDIS statistics are not usable, so the module's
// own counters are the reliable source for the traffic panel.
func readQGDCNT(response string) (sent, received uint64, ok bool) {
	match := qgdcntPattern.FindStringSubmatch(response)
	if len(match) != 3 {
		return 0, 0, false
	}
	sent, err := strconv.ParseUint(match[1], 10, 64)
	if err != nil {
		return 0, 0, false
	}
	received, err = strconv.ParseUint(match[2], 10, 64)
	if err != nil {
		return 0, 0, false
	}
	return sent, received, true
}

func (a *app) platformNetworkTraffic(w http.ResponseWriter) bool {
	if a.demo || a.modem == nil {
		return false
	}

	snapshot := networkTrafficSnapshot{
		Interface:   "Quectel 4G",
		SampledAtMS: time.Now().UnixMilli(),
	}
	response, err := a.runATCommand("AT+QGDCNT?", 3*time.Second)
	if err != nil {
		snapshot.Error = fmt.Sprintf("read module traffic counters: %v", err)
		writeJSON(w, http.StatusOK, snapshot)
		return true
	}
	sent, received, ok := readQGDCNT(response)
	if !ok {
		snapshot.Error = fmt.Sprintf("AT+QGDCNT? returned no usable counters: %s", response)
		writeJSON(w, http.StatusOK, snapshot)
		return true
	}

	current := networkByteCounters{RX: received, TX: sent}
	a.trafficMu.Lock()
	if a.trafficBaselines == nil {
		a.trafficBaselines = make(map[string]networkByteCounters)
	}
	const key = "windows-qgdcnt"
	baseline, exists := a.trafficBaselines[key]
	if !exists || current.RX < baseline.RX || current.TX < baseline.TX {
		baseline = current
		a.trafficBaselines[key] = baseline
	}
	a.trafficMu.Unlock()

	snapshot.Available = true
	snapshot.RXBytes = current.RX
	snapshot.TXBytes = current.TX
	snapshot.SessionRX, snapshot.SessionTX, snapshot.SessionTotal = sessionTrafficFromCounters(current, baseline)
	writeJSON(w, http.StatusOK, snapshot)
	return true
}
