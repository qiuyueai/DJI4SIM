package main

import (
	"fmt"
	"strings"
)

type usbDeviceID struct {
	vendorID  int
	productID int
}

// The first generation DJI 4G module can enumerate with either its DJI USB
// identity or the Baiwang/Quectel EG25-G ECM identity while it is online.
var supportedUSBATDeviceIDs = []usbDeviceID{
	{vendorID: 0x2ca3, productID: 0x4006},
	{vendorID: 0x2c7c, productID: 0x0125},
}

func isSupportedUSBATDevice(vendorID, productID int) bool {
	for _, id := range supportedUSBATDeviceIDs {
		if id.vendorID == vendorID && id.productID == productID {
			return true
		}
	}
	return false
}

func supportedUSBATDeviceList() string {
	parts := make([]string, 0, len(supportedUSBATDeviceIDs))
	for _, id := range supportedUSBATDeviceIDs {
		parts = append(parts, fmt.Sprintf("%04x:%04x", id.vendorID, id.productID))
	}
	return strings.Join(parts, ", ")
}
