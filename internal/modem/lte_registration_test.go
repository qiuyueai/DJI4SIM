package modem

import "testing"

func TestParseCEREG(t *testing.T) {
	status, lac, cellID, ok := parseCEREG("+CEREG: 2,1,\"1A2B\",\"1234567\"\r\nOK")
	if !ok {
		t.Fatal("parseCEREG returned ok=false")
	}
	if status != 1 || lac != "1A2B" || cellID != "1234567" {
		t.Fatalf("parseCEREG = (%d, %q, %q), want (1, 1A2B, 1234567)", status, lac, cellID)
	}
}

func TestParseCGATT(t *testing.T) {
	attached, ok := parseCGATT("+CGATT: 1\r\nOK")
	if !ok || !attached {
		t.Fatalf("parseCGATT attached=%v ok=%v, want true true", attached, ok)
	}
	attached, ok = parseCGATT("+CGATT: 0\r\nOK")
	if !ok || attached {
		t.Fatalf("parseCGATT attached=%v ok=%v, want false true", attached, ok)
	}
}
