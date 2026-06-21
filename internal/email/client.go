package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"task-manager-api/internal/breaker"
)

type Client struct {
	baseURL string
	client  *http.Client
	breaker *breaker.Breaker
}

func New(baseURL string, timeout time.Duration) *Client {
	return &Client{
		baseURL: baseURL,
		client:  &http.Client{Timeout: timeout},
		breaker: breaker.New(3, 10*time.Second),
	}
}

type InvitePayload struct {
	Email   string `json:"email"`
	TeamID  uint64 `json:"team_id"`
	Token   string `json:"token"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

func (c *Client) SendInvite(ctx context.Context, payload InvitePayload) error {
	return c.breaker.Do(func() error {
		b, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/send", bytes.NewReader(b))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			return fmt.Errorf("email service returned %s", resp.Status)
		}
		return nil
	})
}

func (c *Client) BreakerState() breaker.State { return c.breaker.StateValue() }
