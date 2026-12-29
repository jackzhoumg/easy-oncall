// Package platform 让 Operator 只通过管理 API 改平台状态。
package platform

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	Endpoint string
	Token    string
	HTTP     *http.Client
}

type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("api %d: %s", e.Status, e.Body) }

func New(endpoint, token string) *Client {
	return &Client{
		Endpoint: strings.TrimRight(endpoint, "/"),
		Token:    token,
		HTTP:     &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *Client) Do(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.Endpoint+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &APIError{Status: resp.StatusCode, Body: string(raw)}
	}
	if out == nil || len(raw) == 0 || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func IsNotFound(err error) bool {
	apiErr, ok := err.(*APIError)
	return ok && apiErr.Status == http.StatusNotFound
}

type listEnvelope[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

// ListAll 按页拉完列表。平台 page_size 上限 100。
func ListAll[T any](c *Client, path string) ([]T, error) {
	var all []T
	for page := 1; page <= 50; page++ {
		var env listEnvelope[T]
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		if err := c.Do(http.MethodGet, fmt.Sprintf("%s%spage=%d&page_size=100", path, sep, page), nil, &env); err != nil {
			return nil, err
		}
		all = append(all, env.Items...)
		if int64(len(all)) >= env.Total || len(env.Items) == 0 {
			break
		}
	}
	return all, nil
}

type NamedID struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func FindIDByName(items []NamedID, name string) string {
	for _, item := range items {
		if item.Name == name {
			return item.ID
		}
	}
	return ""
}
