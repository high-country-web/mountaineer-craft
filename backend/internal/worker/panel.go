package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type panelAPI interface {
	request(context.Context, string, string, any, any) error
	download(context.Context, string) (io.ReadCloser, error)
}

type panelHTTP struct {
	endpoint, token string
	client          *http.Client
}
type panelError struct {
	status        int
	method, route string
}

func (e *panelError) Error() string {
	return fmt.Sprintf("Panel %s %s returned HTTP %d", e.method, strings.Split(e.route, "?")[0], e.status)
}

func newPanel(c Config) *panelHTTP {
	return &panelHTTP{endpoint: c.Endpoint, token: c.PanelToken, client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (p *panelHTTP) request(parent context.Context, route, method string, body, result any) error {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	var input io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		input = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.endpoint+route, input)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Accept", "application/vnd.pterodactyl.v1+json")
	req.Header.Set("Content-Type", "application/json")
	response, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("Panel %s %s: %w", method, strings.Split(route, "?")[0], err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return &panelError{response.StatusCode, method, route}
	}
	if result == nil || response.StatusCode == 204 {
		return nil
	}
	const max = 32 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, max+1))
	if err != nil {
		return err
	}
	if len(data) > max {
		return fmt.Errorf("Panel response exceeds metadata limit")
	}
	if err = json.Unmarshal(data, result); err != nil {
		return fmt.Errorf("Panel %s %s: invalid JSON: %w", method, strings.Split(route, "?")[0], err)
	}
	return nil
}

func (p *panelHTTP) download(ctx context.Context, id string) (io.ReadCloser, error) {
	var result struct {
		Attributes struct {
			URL string `json:"url"`
		} `json:"attributes"`
	}
	if err := p.request(ctx, "/backups/"+id+"/download", "GET", nil, &result); err != nil {
		return nil, err
	}
	location := result.Attributes.URL
	for redirects := 0; redirects < 5; redirects++ {
		u, err := url.Parse(location)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return nil, fmt.Errorf("invalid backup download URL")
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
		if err != nil {
			return nil, err
		}
		response, err := p.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("backup download: %w", err)
		}
		switch response.StatusCode {
		case 301, 302, 303, 307, 308:
			response.Body.Close()
			next, err := response.Location()
			if err != nil {
				return nil, fmt.Errorf("invalid backup redirect")
			}
			location = next.String()
			continue
		}
		if response.StatusCode != 200 {
			response.Body.Close()
			return nil, fmt.Errorf("backup download returned HTTP %d", response.StatusCode)
		}
		return response.Body, nil
	}
	return nil, fmt.Errorf("too many backup download redirects")
}

type panelBackup struct {
	Locked      bool       `json:"is_locked"`
	UUID        string     `json:"uuid"`
	Name        string     `json:"name"`
	CompletedAt *time.Time `json:"completed_at"`
	Successful  bool       `json:"is_successful"`
	Bytes       int64      `json:"bytes"`
}

func backupDetails(ctx context.Context, p panelAPI, id string) (panelBackup, error) {
	var result struct {
		Attributes panelBackup `json:"attributes"`
	}
	err := p.request(ctx, "/backups/"+id, "GET", nil, &result)
	if err == nil && result.Attributes.UUID != id {
		err = fmt.Errorf("unexpected backup response")
	}
	return result.Attributes, err
}

func powerState(ctx context.Context, p panelAPI) (string, error) {
	var result struct {
		Attributes struct {
			Current string `json:"current_state"`
		} `json:"attributes"`
	}
	err := p.request(ctx, "/resources", "GET", nil, &result)
	if err == nil && result.Attributes.Current == "" {
		err = fmt.Errorf("missing Panel power state")
	}
	return result.Attributes.Current, err
}

func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
