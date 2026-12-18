package netproxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	subscriptionMaxBytes = 4 << 20
	subscriptionMinEvery = 10 * time.Second
)

type SubscriptionStatus struct {
	HasURL       bool       `json:"has_url"`
	URLHost      string     `json:"url_host,omitempty"`
	IntervalMins int        `json:"interval_minutes"`
	AutoUpdate   bool       `json:"auto_update"`
	ConfigExists bool       `json:"config_exists"`
	UpdatedAt    *time.Time `json:"updated_at,omitempty"`
	NextUpdateAt *time.Time `json:"next_update_at,omitempty"`
	LastAttempt  *time.Time `json:"last_attempt_at,omitempty"`
	LastError    string     `json:"last_error,omitempty"`
	LastStatus   int        `json:"last_http_status,omitempty"`
	LastBytes    int        `json:"last_bytes,omitempty"`
	LastConfigH  string     `json:"last_config_sha256,omitempty"`
}

type subscriptionState struct {
	URL          string    `json:"url,omitempty"`
	IntervalMins int       `json:"interval_minutes"`
	AutoUpdate   bool      `json:"auto_update"`
	UpdatedAt    time.Time `json:"updated_at,omitempty"`
	LastAttempt  time.Time `json:"last_attempt_at,omitempty"`
	LastError    string    `json:"last_error,omitempty"`
	LastStatus   int       `json:"last_http_status,omitempty"`
	LastBytes    int       `json:"last_bytes,omitempty"`
	LastConfigH  string    `json:"last_config_sha256,omitempty"`
}

type SubscriptionOptions struct {
	Client           *http.Client
	Now              func() time.Time
	DisableScheduler bool
}

type Subscription struct {
	mu        sync.Mutex
	manager   *Manager
	statePath string
	opts      SubscriptionOptions
	state     subscriptionState
	started   bool
	cancel    context.CancelFunc
	wake      chan struct{}
}

func newSubscription(manager *Manager, statePath string, opts SubscriptionOptions) *Subscription {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Client == nil {
		opts.Client = &http.Client{Timeout: 30 * time.Second}
	}
	s := &Subscription{
		manager:   manager,
		statePath: statePath,
		opts:      opts,
		wake:      make(chan struct{}, 1),
	}
	s.loadLocked()
	if s.state.IntervalMins <= 0 {
		s.state.IntervalMins = 10
	}
	if s.state.IntervalMins > 24*60 {
		s.state.IntervalMins = 24 * 60
	}
	return s
}

func (s *Subscription) loadLocked() {
	data, err := os.ReadFile(s.statePath)
	if err != nil {
		return
	}
	var st subscriptionState
	if json.Unmarshal(data, &st) == nil {
		s.state = st
	}
}

func (s *Subscription) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.statePath), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	temp := s.statePath + ".tmp"
	if err := os.WriteFile(temp, data, 0600); err != nil {
		return err
	}
	return os.Rename(temp, s.statePath)
}

func (s *Subscription) Start() {
	s.mu.Lock()
	if s.started || s.opts.DisableScheduler {
		s.mu.Unlock()
		return
	}
	s.started = true
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.mu.Unlock()
	go s.loop(ctx)
}

func (s *Subscription) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.started = false
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Subscription) loop(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runDue(ctx)
		case <-s.wake:
			s.runDue(ctx)
		}
	}
}

func (s *Subscription) runDue(ctx context.Context) {
	s.mu.Lock()
	due := s.state.URL != "" && s.state.AutoUpdate && s.nextUpdateLocked().Sub(s.opts.Now()) <= 0
	s.mu.Unlock()
	if !due {
		return
	}
	_, _ = s.Update(ctx)
}

func (s *Subscription) nextUpdateLocked() time.Time {
	if s.state.URL == "" {
		return time.Time{}
	}
	if s.state.LastAttempt.IsZero() {
		return time.Time{}
	}
	interval := time.Duration(s.state.IntervalMins) * time.Minute
	if interval < subscriptionMinEvery {
		interval = subscriptionMinEvery
	}
	return s.state.LastAttempt.Add(interval)
}

func (s *Subscription) Status() SubscriptionStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	host := ""
	if parsed, err := url.Parse(s.state.URL); err == nil {
		host = parsed.Host
	}
	status := SubscriptionStatus{
		HasURL:       s.state.URL != "",
		URLHost:      host,
		IntervalMins: s.state.IntervalMins,
		AutoUpdate:   s.state.AutoUpdate,
		ConfigExists: fileExists(s.manager.ConfigPath()),
		LastError:    s.state.LastError,
		LastStatus:   s.state.LastStatus,
		LastBytes:    s.state.LastBytes,
		LastConfigH:  s.state.LastConfigH,
	}
	if !s.state.UpdatedAt.IsZero() {
		t := s.state.UpdatedAt
		status.UpdatedAt = &t
	}
	if !s.state.LastAttempt.IsZero() {
		t := s.state.LastAttempt
		status.LastAttempt = &t
	}
	if next := s.nextUpdateLocked(); !next.IsZero() {
		status.NextUpdateAt = &next
	}
	return status
}

func (s *Subscription) Set(rawURL string, intervalMins int, autoUpdate bool) (SubscriptionStatus, error) {
	cleaned, _, err := normalizeSubscriptionURL(rawURL)
	if err != nil {
		return s.Status(), err
	}
	if intervalMins <= 0 {
		intervalMins = 10
	}
	if intervalMins > 24*60 {
		return s.Status(), errors.New("订阅更新间隔需在 10 分钟到 24 小时之间")
	}
	s.mu.Lock()
	s.state.URL = cleaned
	s.state.IntervalMins = intervalMins
	s.state.AutoUpdate = autoUpdate
	if cleaned == "" {
		s.state.LastError = ""
	}
	if err := s.saveLocked(); err != nil {
		s.mu.Unlock()
		return s.Status(), fmt.Errorf("save subscription: %w", err)
	}
	s.mu.Unlock()
	if cleaned != "" && autoUpdate {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return s.Status(), nil
}

func (s *Subscription) Clear() (SubscriptionStatus, error) {
	s.mu.Lock()
	s.state.URL = ""
	s.state.AutoUpdate = false
	s.state.LastError = ""
	s.state.LastAttempt = time.Time{}
	if err := s.saveLocked(); err != nil {
		s.mu.Unlock()
		return s.Status(), fmt.Errorf("save subscription: %w", err)
	}
	s.mu.Unlock()
	return s.Status(), nil
}

func (s *Subscription) Update(ctx context.Context) (SubscriptionStatus, error) {
	s.mu.Lock()
	raw := s.state.URL
	s.state.LastAttempt = s.opts.Now()
	_ = s.saveLocked()
	s.mu.Unlock()
	if raw == "" {
		return s.Status(), errors.New("尚未配置订阅 URL")
	}
	if _, _, err := normalizeSubscriptionURL(raw); err != nil {
		return s.Status(), err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return s.recordFailure(0, 0, err)
	}
	request.Header.Set("User-Agent", "DJI4SIM-subscription/1.0")
	response, err := s.opts.Client.Do(request)
	if err != nil {
		return s.recordFailure(0, 0, fmt.Errorf("下载订阅失败：%w", err))
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return s.recordFailure(response.StatusCode, 0, fmt.Errorf("订阅服务器返回 HTTP %d", response.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, subscriptionMaxBytes+1))
	if err != nil {
		return s.recordFailure(response.StatusCode, 0, fmt.Errorf("读取订阅内容失败：%w", err))
	}
	if len(data) > subscriptionMaxBytes {
		return s.recordFailure(response.StatusCode, len(data), errors.New("订阅内容超过 4 MiB"))
	}
	if err := validateClashConfig(data); err != nil {
		return s.recordFailure(response.StatusCode, len(data), fmt.Errorf("订阅内容不是可用的 Clash 配置：%w", err))
	}
	if _, err := s.manager.SetConfig(data); err != nil {
		return s.recordFailure(response.StatusCode, len(data), err)
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	s.mu.Lock()
	s.state.LastError = ""
	s.state.LastStatus = response.StatusCode
	s.state.LastBytes = len(data)
	s.state.LastConfigH = digest
	s.state.UpdatedAt = s.opts.Now()
	_ = s.saveLocked()
	s.mu.Unlock()
	return s.Status(), nil
}

func (s *Subscription) recordFailure(code, size int, err error) (SubscriptionStatus, error) {
	s.mu.Lock()
	s.state.LastError = err.Error()
	s.state.LastStatus = code
	s.state.LastBytes = size
	_ = s.saveLocked()
	s.mu.Unlock()
	return s.Status(), err
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func normalizeSubscriptionURL(raw string) (string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", nil
	}
	if len(trimmed) > 2048 {
		return "", "", errors.New("订阅 URL 过长")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", "", errors.New("订阅 URL 格式无效")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", "", errors.New("订阅 URL 只支持 http/https")
	}
	if parsed.Host == "" {
		return "", "", errors.New("订阅 URL 缺少主机名")
	}
	if parsed.User != nil {
		return "", "", errors.New("订阅 URL 不支持内嵌用户名密码，请使用查询参数令牌")
	}
	return parsed.String(), parsed.Host, nil
}

func ValidateSubscriptionArgs(raw any) error {
	text, ok := raw.(string)
	if !ok {
		return errors.New("url 必须是字符串")
	}
	if len(strings.TrimSpace(text)) > 2048 {
		return errors.New("订阅 URL 过长")
	}
	_, _, err := normalizeSubscriptionURL(text)
	return err
}
