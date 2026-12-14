package docker

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type PortBinding struct {
	HostBind  string
	HostPort  int
	GuestPort int
	Proto     string
}

type Event struct {
	Type   string `json:"Type"`
	Action string `json:"Action"`
	Actor  struct {
		ID string `json:"ID"`
	} `json:"Actor"`
}

type Client struct {
	sockPath string
	http     *http.Client
}

func NewClient(sockPath string) *Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sockPath)
		},
	}
	return &Client{
		sockPath: sockPath,
		http:     &http.Client{Transport: transport},
	}
}

func (c *Client) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/_ping", nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("docker ping returned %s", resp.Status)
	}
	return nil
}

func (c *Client) WaitReady(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if err := c.Ping(ctx); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for Docker daemon at %s", c.sockPath)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (c *Client) ListRunningContainers(ctx context.Context) (map[string][]PortBinding, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list containers returned %s", resp.Status)
	}

	var items []struct {
		ID    string `json:"Id"`
		Ports []struct {
			IP          string `json:"IP"`
			PublicPort  int    `json:"PublicPort"`
			PrivatePort int    `json:"PrivatePort"`
			Type        string `json:"Type"`
		} `json:"Ports"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil, err
	}

	res := make(map[string][]PortBinding, len(items))
	for _, it := range items {
		var bindings []PortBinding
		for _, p := range it.Ports {
			if p.PublicPort <= 0 || strings.ToLower(p.Type) != "tcp" {
				continue
			}
			bindings = append(bindings, PortBinding{
				HostBind:  normalizeHostBind(p.IP),
				HostPort:  p.PublicPort,
				GuestPort: p.PublicPort,
				Proto:     "tcp",
			})
		}
		if len(bindings) > 0 {
			res[it.ID] = dedupeBindings(bindings)
		}
	}
	return res, nil
}

func (c *Client) InspectContainerPorts(ctx context.Context, containerID string) ([]PortBinding, error) {
	endpoint := fmt.Sprintf("http://docker/containers/%s/json", url.PathEscape(containerID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("inspect container %s returned %s", containerID, resp.Status)
	}

	var payload struct {
		NetworkSettings struct {
			Ports map[string][]struct {
				HostIP   string `json:"HostIp"`
				HostPort string `json:"HostPort"`
			} `json:"Ports"`
		} `json:"NetworkSettings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}

	return ParseInspectPorts(payload.NetworkSettings.Ports), nil
}

func ParseInspectPorts(ports map[string][]struct {
	HostIP   string `json:"HostIp"`
	HostPort string `json:"HostPort"`
}) []PortBinding {
	var bindings []PortBinding
	for key, hostBindings := range ports {
		if strings.HasSuffix(strings.ToLower(key), "/udp") {
			continue
		}
		for _, hb := range hostBindings {
			hp, err := strconv.Atoi(hb.HostPort)
			if err != nil || hp <= 0 {
				continue
			}
			bindings = append(bindings, PortBinding{
				HostBind:  normalizeHostBind(hb.HostIP),
				HostPort:  hp,
				GuestPort: hp,
				Proto:     "tcp",
			})
		}
	}
	return dedupeBindings(bindings)
}

func (c *Client) StreamEvents(ctx context.Context, onEvent func(Event)) error {
	filters := url.QueryEscape(`{"type":["container"],"event":["start","die","stop"]}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/events?filters="+filters, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("events stream returned %s", resp.Status)
	}

	reader := bufio.NewReader(resp.Body)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			var ev Event
			if jerr := json.Unmarshal(line, &ev); jerr == nil && ev.Actor.ID != "" {
				onEvent(ev)
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func normalizeHostBind(ip string) string {
	switch strings.TrimSpace(ip) {
	case "", "0.0.0.0", "::", "[::]":
		return "127.0.0.1"
	default:
		return ip
	}
}

func dedupeBindings(in []PortBinding) []PortBinding {
	seen := make(map[PortBinding]struct{}, len(in))
	out := make([]PortBinding, 0, len(in))
	for _, b := range in {
		if _, ok := seen[b]; ok {
			continue
		}
		seen[b] = struct{}{}
		out = append(out, b)
	}
	return out
}
