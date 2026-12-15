package main

import "testing"

func TestNormalizeDialNumber(t *testing.T) {
	cases := map[string]string{
		"13800138000":       "13800138000",
		"+86 138-0013-8000": "+8613800138000",
		"(010) 1234-5678":   "01012345678",
	}
	for input, want := range cases {
		got, err := normalizeDialNumber(input)
		if err != nil {
			t.Fatalf("normalizeDialNumber(%q) error = %v", input, err)
		}
		if got != want {
			t.Fatalf("normalizeDialNumber(%q) = %q want %q", input, got, want)
		}
	}
	for _, input := range []string{"", "abc", "+", "12+34"} {
		if _, err := normalizeDialNumber(input); err == nil {
			t.Fatalf("normalizeDialNumber(%q) unexpectedly succeeded", input)
		}
	}
}

func TestParseCallStatus(t *testing.T) {
	cpas, ok := parseCPASResponse("+CPAS: 4\r\nOK")
	if !ok || cpas != 4 {
		t.Fatalf("parseCPASResponse() = %d, %v", cpas, ok)
	}
	calls := parseCLCCResponse("+CLCC: 1,1,4,0,0,\"+8613800138000\",145\r\n" +
		"+CLCC: 2,0,0,0,0,\"10086\",129\r\n" +
		"+CLCC: 3,1,0,1,0,\"\",128\r\nOK")
	if len(calls) != 3 {
		t.Fatalf("parseCLCCResponse() len = %d want 3", len(calls))
	}
	if calls[0].State != "incoming" || calls[0].Direction != "incoming" || calls[0].Number != "+8613800138000" {
		t.Fatalf("unexpected incoming call: %#v", calls[0])
	}
	if got := deriveCallState(4, true, []callEntry{calls[0]}); got != "ringing" {
		t.Fatalf("deriveCallState() = %q want ringing", got)
	}
	if got := deriveCallState(0, true, nil); got != "idle" {
		t.Fatalf("idle deriveCallState() = %q", got)
	}
}
