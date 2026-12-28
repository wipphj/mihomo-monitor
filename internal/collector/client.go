package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// Client 封装对 mihomo 控制器的只读 HTTP 与 WebSocket 访问，支持 TCP 与 Unix Socket。
type Client struct {
	baseURL    string
	unixSocket string
	secret     string
	httpClient *http.Client
	wsDialer   *websocket.Dialer
}

func NewClient(baseURL, unixSocket, secret string) *Client {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "http://127.0.0.1:9090"
	}

	var transport *http.Transport
	dialer := &websocket.Dialer{
		HandshakeTimeout: 8 * time.Second,
	}

	if unixSocket != "" {
		base = "http://unix"
		transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", unixSocket)
			},
		}
		dialer.NetDialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", unixSocket)
		}
	} else {
		transport = &http.Transport{
			MaxIdleConns:    4,
			IdleConnTimeout: 30 * time.Second,
		}
	}

	return &Client{
		baseURL:    base,
		unixSocket: unixSocket,
		secret:     secret,
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   8 * time.Second,
		},
		wsDialer: dialer,
	}
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("mihomo %s 返回 HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) DialConnectionsWS(ctx context.Context, intervalMs int) (*websocket.Conn, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	default:
		u.Scheme = "ws"
	}
	u.Path = "/connections"
	q := u.Query()
	q.Set("interval", fmt.Sprintf("%d", intervalMs))
	if c.secret != "" {
		q.Set("token", c.secret)
	}
	u.RawQuery = q.Encode()

	header := http.Header{}
	if c.secret != "" {
		header.Set("Authorization", "Bearer "+c.secret)
	}

	conn, _, err := c.wsDialer.DialContext(ctx, u.String(), header)
	if err != nil {
		return nil, err
	}
	return conn, nil
}
