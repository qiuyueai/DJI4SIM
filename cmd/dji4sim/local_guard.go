package main

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

func isLoopbackListen(listen string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return false
	}
	return isLoopbackHost(host)
}

func isLoopbackHost(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	value = strings.Trim(value, "[]")
	if strings.EqualFold(value, "localhost") {
		return true
	}
	ip := net.ParseIP(value)
	return ip != nil && ip.IsLoopback()
}

func localRequestGuard(next http.Handler, allowLAN bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localRequestAllowed(r, allowLAN) {
			writeError(w, http.StatusForbidden, "request rejected by local origin policy")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func localRequestAllowed(r *http.Request, allowLAN bool) bool {
	if !allowLAN && !isLoopbackHost(r.Host) {
		return false
	}
	if site := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); site != "" {
		if site != "same-origin" && site != "none" {
			return false
		}
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	if allowLAN {
		return strings.EqualFold(parsed.Host, r.Host)
	}
	return isLoopbackHost(parsed.Host)
}

func listenGuard(listen string, allowLAN bool) error {
	if allowLAN {
		return nil
	}
	if !isLoopbackListen(listen) {
		return errors.New("refusing non-loopback listen address without -allow-lan")
	}
	return nil
}
