package main

import (
	"errors"
	"net/http"

	"dji4sim/internal/netproxy"
)

func proxyControlErrorStatus(err error) int {
	switch {
	case errors.Is(err, netproxy.ErrProxyNotRunning):
		return http.StatusConflict
	case errors.Is(err, netproxy.ErrInvalidProxyOption), errors.Is(err, netproxy.ErrRulesNotUpdatable):
		return http.StatusBadRequest
	default:
		return http.StatusBadGateway
	}
}

func (a *app) proxyOptions(w http.ResponseWriter, _ *http.Request) {
	a.initRuntimeFeatures()
	writeJSON(w, http.StatusOK, a.proxy.ProxyOptions())
}

func (a *app) selectProxyGroup(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	var body struct {
		Group string `json:"group"`
		Name  string `json:"name"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	options, err := a.proxy.SelectProxy(body.Group, body.Name)
	if err != nil {
		writeError(w, proxyControlErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "options": options})
}

func (a *app) setProxyMode(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	var body struct {
		Mode string `json:"mode"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	options, err := a.proxy.SetProxyMode(body.Mode)
	if err != nil {
		writeError(w, proxyControlErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "options": options})
}

func (a *app) updateProxyRules(w http.ResponseWriter, _ *http.Request) {
	a.initRuntimeFeatures()
	result, err := a.proxy.UpdateRules()
	if err != nil {
		writeError(w, proxyControlErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": result})
}

func (a *app) setProxyTUN(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	status, err := a.proxy.SetTUNEnabled(body.Enabled)
	if err != nil {
		writeError(w, proxyControlErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"status":  status,
		"options": a.proxy.ProxyOptions(),
	})
}
