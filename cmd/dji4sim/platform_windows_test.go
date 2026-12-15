//go:build windows

package main

import "testing"

func TestReadQGDCNT(t *testing.T) {
	sent, received, ok := readQGDCNT("\r\n+QGDCNT: 17395396,70165645\r\n\r\nOK\r\n")
	if !ok {
		t.Fatal("readQGDCNT returned ok=false")
	}
	if sent != 17395396 || received != 70165645 {
		t.Fatalf("readQGDCNT = (%d, %d), want (17395396, 70165645)", sent, received)
	}
}

func TestActiveUSBNetworkInterface(t *testing.T) {
	if !isActiveUSBNetworkInterface(macNetInterface{Name: "以太网", Status: "active", Kind: "usb-ethernet"}) {
		t.Fatal("usb-ethernet interface should be active")
	}
	if isActiveUSBNetworkInterface(macNetInterface{Name: "以太网", Status: "inactive", Kind: "usb-ethernet"}) {
		t.Fatal("inactive usb-ethernet interface should not be active")
	}
	if isActiveUSBNetworkInterface(macNetInterface{Name: "en0", Status: "active", Kind: "ethernet"}) {
		t.Fatal("en0 must not be treated as the USB interface")
	}
}
