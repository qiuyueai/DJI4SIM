package main

import "testing"

func TestSupportedUSBATDevice(t *testing.T) {
	tests := []struct {
		name      string
		vendorID  int
		productID int
		want      bool
	}{
		{name: "DJI identity", vendorID: 0x2ca3, productID: 0x4006, want: true},
		{name: "Baiwang Quectel ECM identity", vendorID: 0x2c7c, productID: 0x0125, want: true},
		{name: "unknown Quectel product", vendorID: 0x2c7c, productID: 0x9999, want: false},
		{name: "unknown vendor", vendorID: 0x1234, productID: 0x4006, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isSupportedUSBATDevice(tt.vendorID, tt.productID); got != tt.want {
				t.Fatalf("isSupportedUSBATDevice(%04x, %04x) = %v, want %v",
					tt.vendorID, tt.productID, got, tt.want)
			}
		})
	}
}

func TestUSBDeviceModeLabel(t *testing.T) {
	tests := []struct {
		name       string
		interfaces []usbInterfaceStatus
		want       string
	}{
		{
			name: "AT and ECM network interfaces",
			interfaces: []usbInterfaceStatus{
				{Number: 2, Class: 255},
				{Number: 4, Class: 2, Subclass: 6},
				{Number: 5, Class: 10},
			},
			want: "USB AT + ECM network mode",
		},
		{
			name:       "vendor-specific only",
			interfaces: []usbInterfaceStatus{{Number: 0, Class: 255}, {Number: 1, Class: 255}},
			want:       "vendor-specific QMI/diagnostic mode",
		},
		{
			name:       "other composition",
			interfaces: []usbInterfaceStatus{{Number: 0, Class: 2}, {Number: 1, Class: 10}},
			want:       "vendor-specific USB mode",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := usbDeviceModeLabel(tt.interfaces); got != tt.want {
				t.Fatalf("usbDeviceModeLabel() = %q, want %q", got, tt.want)
			}
		})
	}
}
