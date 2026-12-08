package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/certimate-go/certimate/pkg/plugin"
)

type accessConfig struct {
	Token   string `json:"token"`
	UserKey string `json:"userKey"`
}

type optionsConfig struct {
	Device   string `json:"device"`
	Sound    string `json:"sound"`
	Priority string `json:"priority"`
}

func (*server) Process(ctx context.Context, req *plugin.Request, _ *slog.Logger) (*plugin.Result, error) {
	var access accessConfig
	if req.AccessConfigJSON != "" {
		if err := json.Unmarshal([]byte(req.AccessConfigJSON), &access); err != nil {
			return nil, errors.New("invalid notification access configuration")
		}
	}
	var options optionsConfig
	if req.ExtendedConfigJSON != "" {
		if err := json.Unmarshal([]byte(req.ExtendedConfigJSON), &options); err != nil {
			return nil, errors.New("invalid notification config configuration")
		}
	}

	if strings.TrimSpace(access.Token) == "" {
		return nil, errors.New("token is required")
	}
	if strings.TrimSpace(access.UserKey) == "" {
		return nil, errors.New("userKey is required")
	}

	if err := notify(ctx, access, options, req.Notify.Subject, req.Notify.Message); err != nil {
		return nil, err
	}
	return &plugin.Result{Notify: &plugin.NotifyResult{}}, nil
}

func notify(ctx context.Context, access accessConfig, options optionsConfig, subject, message string) error {
	priority := 0
	if options.Priority != "" {
		value, err := strconv.Atoi(options.Priority)
		if err != nil || value < -2 || value > 1 {
			return errors.New("invalid Pushover priority")
		}
		priority = value
	}
	payload := map[string]any{
		"token": access.Token, "user": access.UserKey, "title": subject, "message": message, "priority": priority,
	}
	if options.Device != "" {
		payload["device"] = options.Device
	}
	if options.Sound != "" {
		payload["sound"] = options.Sound
	}
	body, err := sendJSON(ctx, "https://api.pushover.net/1/messages.json", nil, payload)
	if err != nil {
		return err
	}
	var response struct {
		Status int `json:"status"`
	}
	if err := json.Unmarshal(body, &response); err != nil || response.Status != 1 {
		return errors.New("Pushover rejected the notification")
	}
	return nil
}

func sendJSON(ctx context.Context, endpoint string, headers http.Header, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("failed to encode notification")
	}
	return send(ctx, http.MethodPost, endpoint, "application/json", bytes.NewReader(body), headers)
}

var client = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func send(ctx context.Context, method, endpoint, contentType string, body io.Reader, headers http.Header) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errors.New("invalid notification URL")
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}

	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("request to provider failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("provider returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return nil, errors.New("failed to read provider response")
	}
	return data, nil
}
