package main

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type callEntry struct {
	ID         int    `json:"id"`
	Direction  string `json:"direction"`
	State      string `json:"state"`
	Mode       string `json:"mode"`
	Multiparty bool   `json:"multiparty"`
	Number     string `json:"number,omitempty"`
	NumberType int    `json:"number_type,omitempty"`
}

type callSnapshot struct {
	Available bool        `json:"available"`
	State     string      `json:"state"`
	CPAS      int         `json:"cpas"`
	Calls     []callEntry `json:"calls"`
	Error     string      `json:"error,omitempty"`
}

var (
	callNumberPattern = regexp.MustCompile(`^[+]?[0-9]{1,32}$`)
	cpasPattern       = regexp.MustCompile(`\+CPAS:\s*(\d+)`)
)

func normalizeDialNumber(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	value = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", "\t", "").Replace(value)
	if value == "" {
		return "", fmt.Errorf("phone number is required")
	}
	if !callNumberPattern.MatchString(value) {
		return "", fmt.Errorf("phone number may contain digits and an optional leading +")
	}
	return value, nil
}

func parseCPASResponse(resp string) (int, bool) {
	match := cpasPattern.FindStringSubmatch(resp)
	if len(match) != 2 {
		return 0, false
	}
	value, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, false
	}
	return value, true
}

func parseCLCCResponse(resp string) []callEntry {
	calls := make([]callEntry, 0)
	for _, line := range splitATLines(resp) {
		if !strings.HasPrefix(line, "+CLCC:") {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(line, "+CLCC:"))
		parts := strings.Split(body, ",")
		if len(parts) < 7 {
			continue
		}
		id, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil {
			continue
		}
		direction, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil {
			continue
		}
		state, err := strconv.Atoi(strings.TrimSpace(parts[2]))
		if err != nil {
			continue
		}
		mode, err := strconv.Atoi(strings.TrimSpace(parts[3]))
		if err != nil {
			continue
		}
		numberType, _ := strconv.Atoi(strings.TrimSpace(parts[6]))
		calls = append(calls, callEntry{
			ID:         id,
			Direction:  callDirection(direction),
			State:      callStateName(state),
			Mode:       callModeName(mode),
			Multiparty: strings.TrimSpace(parts[4]) == "1",
			Number:     strings.Trim(strings.TrimSpace(parts[5]), "\""),
			NumberType: numberType,
		})
	}
	return calls
}

func callDirection(value int) string {
	switch value {
	case 0:
		return "outgoing"
	case 1:
		return "incoming"
	default:
		return "unknown"
	}
}

func callStateName(value int) string {
	switch value {
	case 0:
		return "active"
	case 1:
		return "held"
	case 2:
		return "dialing"
	case 3:
		return "alerting"
	case 4:
		return "incoming"
	case 5:
		return "waiting"
	default:
		return "unknown"
	}
}

func callModeName(value int) string {
	switch value {
	case 0:
		return "voice"
	case 1:
		return "data"
	case 2:
		return "fax"
	default:
		return "unknown"
	}
}

func deriveCallState(cpas int, cpasOK bool, voiceCalls []callEntry) string {
	hasIncoming := false
	hasDialing := false
	hasActive := false
	hasHeld := false
	for _, call := range voiceCalls {
		switch call.State {
		case "incoming", "waiting":
			hasIncoming = true
		case "dialing", "alerting":
			hasDialing = true
		case "active":
			hasActive = true
		case "held":
			hasHeld = true
		}
	}
	switch {
	case hasIncoming:
		return "ringing"
	case hasActive:
		return "active"
	case hasDialing:
		return "dialing"
	case hasHeld:
		return "held"
	}
	if !cpasOK {
		return "unknown"
	}
	switch cpas {
	case 0:
		return "idle"
	case 3:
		return "ringing"
	case 4, 6:
		return "active"
	case 5:
		return "held"
	default:
		return "unknown"
	}
}

func (a *app) callStatus() callSnapshot {
	snapshot := callSnapshot{State: "unknown", Calls: []callEntry{}}
	if a.demo {
		snapshot.Available = true
		snapshot.State = "idle"
		return snapshot
	}
	cpasResp, cpasErr := a.runATCommand("AT+CPAS", 5*time.Second)
	clccResp, clccErr := a.runATCommand("AT+CLCC", 5*time.Second)
	cpas, cpasOK := parseCPASResponse(cpasResp)
	if cpasErr != nil || atResponseIsError(cpasResp) {
		cpasOK = false
	}
	clccOK := clccErr == nil && !atResponseIsError(clccResp)
	if cpasOK {
		snapshot.CPAS = cpas
	}
	snapshot.Available = cpasOK || clccOK
	if !snapshot.Available {
		parts := make([]string, 0, 2)
		if cpasErr != nil {
			parts = append(parts, cpasErr.Error())
		}
		if clccErr != nil {
			parts = append(parts, clccErr.Error())
		}
		snapshot.Error = strings.Join(parts, "; ")
		return snapshot
	}
	allCalls := parseCLCCResponse(clccResp)
	for _, call := range allCalls {
		if call.Mode == "voice" {
			snapshot.Calls = append(snapshot.Calls, call)
		}
	}
	snapshot.State = deriveCallState(cpas, cpasOK, snapshot.Calls)
	return snapshot
}

func (a *app) dialCall(number string) error {
	a.callMu.Lock()
	defer a.callMu.Unlock()
	response, err := a.runATCommand("ATD"+number+";", 30*time.Second)
	if err != nil {
		return err
	}
	if atResponseIsError(response) || strings.Contains(strings.ToUpper(response), "BUSY") ||
		strings.Contains(strings.ToUpper(response), "NO CARRIER") ||
		strings.Contains(strings.ToUpper(response), "NO DIALTONE") {
		return fmt.Errorf("dial failed: %s", strings.TrimSpace(response))
	}
	return nil
}

func (a *app) answerCall() error {
	a.callMu.Lock()
	defer a.callMu.Unlock()
	response, err := a.runATCommand("ATA", 20*time.Second)
	if err != nil {
		return err
	}
	if atResponseIsError(response) {
		return fmt.Errorf("answer failed: %s", strings.TrimSpace(response))
	}
	return nil
}

func (a *app) hangupCall() error {
	a.callMu.Lock()
	defer a.callMu.Unlock()
	response, err := a.runATCommand("ATH", 15*time.Second)
	if err != nil {
		return err
	}
	if atResponseIsError(response) {
		return fmt.Errorf("hangup failed: %s", strings.TrimSpace(response))
	}
	return nil
}

func (a *app) calls(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.callStatus())
}

func (a *app) dialCallHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Number string `json:"number"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	number, err := normalizeDialNumber(body.Number)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.dialCall(number); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "number": number})
}

func (a *app) answerCallHandler(w http.ResponseWriter, _ *http.Request) {
	if err := a.answerCall(); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) hangupCallHandler(w http.ResponseWriter, _ *http.Request) {
	if err := a.hangupCall(); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
