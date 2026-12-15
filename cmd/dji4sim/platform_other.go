//go:build !windows

package main

import (
	"errors"
	"net/http"
)

func discoverWindowsATPort() (string, error) {
	return "", errors.New("Windows serial discovery is not available on this platform")
}

func discoverWindowsNetworkInterfaces() []macNetInterface {
	return nil
}

func discoverWindowsDefaultRoute() macDefaultRoute {
	return macDefaultRoute{}
}

func discoverWindowsUSBDevice() *usbDeviceStatus {
	return nil
}

func (a *app) platformNetworkTraffic(_ http.ResponseWriter) bool {
	return false
}
