package syncstate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

var ErrUnauthorized = errors.New("syncstate: unauthorized")

type Batch struct {
	ID         int64  `json:"id"`
	DeviceID   string `json:"deviceId"`
	Seq        int64  `json:"seq"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
	CreatedAt  string `json:"createdAt,omitempty"`
}

type Client struct {
	BaseURL   string
	AuthToken string
	HTTP      *http.Client
}

func (c *Client) base() string {
	base := strings.TrimSpace(c.BaseURL)
	return strings.TrimRight(base, "/")
}

func (c *Client) do(ctx context.Context, req *http.Request) ([]byte, error) {
	if token := strings.TrimSpace(c.AuthToken); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/json")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("syncstate: %w", err)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("syncstate: %w", err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return body, nil
	}
	msg := strings.TrimSpace(string(body))
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("%w: %s", ErrUnauthorized, msg)
	}
	if msg == "" {
		msg = resp.Status
	}
	return nil, fmt.Errorf("syncstate: %s: %s", resp.Status, msg)
}

func (c *Client) Push(ctx context.Context, b Batch) error {
	payload := map[string]any{
		"deviceId":   b.DeviceID,
		"seq":        b.Seq,
		"nonce":      b.Nonce,
		"ciphertext": b.Ciphertext,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/v1/batches", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	_, err = c.do(ctx, req)
	return err
}

type pullResponse struct {
	Batches []Batch `json:"batches"`
	Cursor  int64   `json:"cursor"`
}

func (c *Client) Pull(ctx context.Context, after int64) ([]Batch, int64, error) {
	u := c.base() + "/v1/batches?after=" + url.QueryEscape(strconv.FormatInt(after, 10))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, after, err
	}
	body, err := c.do(ctx, req)
	if err != nil {
		return nil, after, err
	}
	var resp pullResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, after, fmt.Errorf("syncstate: decode pull: %w", err)
	}
	cursor := resp.Cursor
	if cursor < after {
		cursor = after
	}
	for _, b := range resp.Batches {
		if b.ID > cursor {
			cursor = b.ID
		}
	}
	return resp.Batches, cursor, nil
}
