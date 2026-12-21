package jellyfin

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"strings"
	"time"
)

type DiscoveredServer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Discover broadcasts Jellyfin's UDP discovery request and collects replies until ctx ends.
func Discover(ctx context.Context) ([]DiscoveredServer, error) {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	dst := &net.UDPAddr{IP: net.IPv4bcast, Port: 7359}
	if _, err := conn.WriteToUDP([]byte("Who is JellyfinServer?"), dst); err != nil {
		return nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(2 * time.Second)
	}
	_ = conn.SetReadDeadline(deadline)

	seen := map[string]bool{}
	var found []DiscoveredServer
	buf := make([]byte, 2048)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			break // deadline reached
		}
		srv, ok := parseDiscoveryReply(buf[:n], from.IP)
		if ok && !seen[srv.ID] {
			seen[srv.ID] = true
			found = append(found, srv)
		}
	}
	return found, nil
}

// parseDiscoveryReply builds the server URL from the reply's sender address,
// because servers in containers often advertise an internal address.
func parseDiscoveryReply(data []byte, from net.IP) (DiscoveredServer, bool) {
	var reply struct {
		Address string `json:"Address"`
		ID      string `json:"Id"`
		Name    string `json:"Name"`
	}
	if json.Unmarshal(data, &reply) != nil || reply.ID == "" {
		return DiscoveredServer{}, false
	}
	u, err := url.Parse(reply.Address)
	if err != nil || u.Host == "" {
		u = &url.URL{Scheme: "http", Host: "x:8096"}
	}
	port := u.Port()
	if port == "" {
		port = "8096"
	}
	u.Host = net.JoinHostPort(from.String(), port)
	return DiscoveredServer{ID: reply.ID, Name: reply.Name, URL: strings.TrimRight(u.String(), "/")}, true
}

// CandidateURLs expands what a user typed (e.g. "192.168.1.5") into URLs worth trying.
func CandidateURLs(input string) []string {
	input = strings.TrimRight(strings.TrimSpace(input), "/")
	if input == "" {
		return nil
	}
	if strings.Contains(input, "://") {
		return []string{input}
	}
	u, err := url.Parse("http://" + input)
	if err != nil {
		return nil
	}
	if u.Port() != "" {
		return []string{"http://" + input, "https://" + input}
	}
	host := u.Host
	rest := strings.TrimPrefix(input, host)
	return []string{
		"http://" + net.JoinHostPort(u.Hostname(), "8096") + rest,
		"https://" + host + rest,
		"http://" + host + rest,
	}
}
