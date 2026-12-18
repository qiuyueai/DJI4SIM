package main

import "testing"

func TestParseUSBATIMEI(t *testing.T) {
	resp := "AT+CGSN\r\n860000000000001\r\nOK"
	if got := parseUSBATIMEI(resp); got != "860000000000001" {
		t.Fatalf("parseUSBATIMEI() = %q, want IMEI from QDC507 response", got)
	}
	if got := parseUSBATIMEI("AT+CGSN\r\nERROR"); got != "" {
		t.Fatalf("parseUSBATIMEI() = %q for error response, want empty", got)
	}
}

func TestParseUSBATCGATT(t *testing.T) {
	if !parseUSBATCGATT("AT+CGATT?\r\n+CGATT: 1\r\nOK") {
		t.Fatal("parseUSBATCGATT() = false for attached response")
	}
	if parseUSBATCGATT("AT+CGATT?\r\n+CGATT: 0\r\nOK") {
		t.Fatal("parseUSBATCGATT() = true for detached response")
	}
}

func TestParseUSBATQCSQ(t *testing.T) {
	rsrp, rsrq, ok := parseUSBATQCSQ("AT+QCSQ\r\n+QCSQ: \"LTE\",73,-98,167,-7\r\nOK")
	if !ok || rsrp != -98 || rsrq != -7 {
		t.Fatalf("parseUSBATQCSQ() = (%d, %d, %v), want (-98, -7, true)", rsrp, rsrq, ok)
	}
	if _, _, ok := parseUSBATQCSQ("AT+QCSQ\r\n+QCSQ: \"WCDMA\",-70\r\nOK"); ok {
		t.Fatal("parseUSBATQCSQ() accepted a non-LTE response")
	}
}
