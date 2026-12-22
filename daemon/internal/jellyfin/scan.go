package jellyfin

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// DefaultPort is Jellyfin's HTTP port.
const DefaultPort = 8096

// Scan looks for Jellyfin's web port on the given hosts. It finds servers whose UDP
// discovery can't be reached, which is typical for Jellyfin in Docker without port 7359 published.
func Scan(ctx context.Context, hosts []net.IP, port int) []DiscoveredServer {
	client := &http.Client{
		Transport: &http.Transport{
			DialContext:       (&net.Dialer{Timeout: 400 * time.Millisecond}).DialContext,
			DisableKeepAlives: true,
		},
		Timeout: 1500 * time.Millisecond,
	}
	var (
		mu    sync.Mutex
		found []DiscoveredServer
		seen  = map[string]bool{}
		wg    sync.WaitGroup
		slots = make(chan struct{}, 128)
	)
	for _, ip := range hosts {
		select {
		case <-ctx.Done():
			wg.Wait()
			return found
		case slots <- struct{}{}:
		}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			srv, ok := probe(ctx, client, "http://"+net.JoinHostPort(ip.String(), strconv.Itoa(port)))
			if !ok {
				return
			}
			mu.Lock()
			if !seen[srv.ID] {
				seen[srv.ID] = true
				found = append(found, srv)
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return found
}

func probe(ctx context.Context, client *http.Client, base string) (DiscoveredServer, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/System/Info/Public", nil)
	if err != nil {
		return DiscoveredServer{}, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return DiscoveredServer{}, false
	}
	defer resp.Body.Close()
	var info struct {
		ID          string `json:"Id"`
		ServerName  string `json:"ServerName"`
		ProductName string `json:"ProductName"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 64<<10)).Decode(&info) != nil ||
		info.ID == "" || info.ProductName != "Jellyfin Server" {
		return DiscoveredServer{}, false
	}
	return DiscoveredServer{ID: info.ID, Name: info.ServerName, URL: base}, true
}

// LocalHosts lists the other addresses on this device's private IPv4 networks,
// limited to each interface's own /24 so a large network doesn't mean a long scan.
func LocalHosts() []net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var hosts []net.IP
	seen := map[string]bool{}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			for _, ip := range subnetHosts(ipn) {
				if !seen[ip.String()] {
					seen[ip.String()] = true
					hosts = append(hosts, ip)
				}
			}
		}
	}
	return hosts
}

func subnetHosts(ipn *net.IPNet) []net.IP {
	self := ipn.IP.To4()
	if self == nil || !self.IsPrivate() {
		return nil
	}
	ones, _ := ipn.Mask.Size()
	if ones < 24 {
		ones = 24
	}
	if ones > 30 {
		return nil
	}
	mask := net.CIDRMask(ones, 32)
	base := self.Mask(mask)
	size := 1 << (32 - ones)
	var hosts []net.IP
	for i := 1; i < size-1; i++ {
		ip := make(net.IP, 4)
		copy(ip, base)
		n := uint32(ip[0])<<24 | uint32(ip[1])<<16 | uint32(ip[2])<<8 | uint32(ip[3]) + uint32(i)
		ip[0], ip[1], ip[2], ip[3] = byte(n>>24), byte(n>>16), byte(n>>8), byte(n)
		if !ip.Equal(self) {
			hosts = append(hosts, ip)
		}
	}
	return hosts
}
