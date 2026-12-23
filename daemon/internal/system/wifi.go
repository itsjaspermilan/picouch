package system

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Network struct {
	SSID      string `json:"ssid"`
	Signal    int    `json:"signal"`
	Connected bool   `json:"connected"`
	Secured   bool   `json:"secured"`
}

func ScanWiFi(ctx context.Context) ([]Network, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// SSID is last so colons and backslashes in names need no escaping.
	out, err := exec.CommandContext(ctx, "nmcli", "-t", "-e", "no", "-f", "IN-USE,SIGNAL,SECURITY,SSID",
		"device", "wifi", "list", "--rescan", "yes").Output()
	if err != nil {
		return nil, err
	}
	return networks(string(out)), nil
}

func networks(output string) []Network {
	best := make(map[string]Network)
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.SplitN(line, ":", 4)
		if len(fields) != 4 || fields[3] == "" || !utf8.ValidString(fields[3]) {
			continue
		}
		signal, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		security := fields[2]
		if strings.Contains(security, "802.1X") || strings.Contains(security, "WEP") {
			continue
		}
		n := Network{
			SSID: fields[3], Signal: signal, Connected: fields[0] == "*",
			Secured: strings.Contains(security, "WPA"),
		}
		if prev, ok := best[n.SSID]; !ok || stronger(n, prev) < 0 {
			best[n.SSID] = n
		}
	}
	list := make([]Network, 0, len(best))
	for _, n := range best {
		list = append(list, n)
	}
	slices.SortFunc(list, stronger)
	return list
}

func stronger(a, b Network) int {
	if a.Connected != b.Connected {
		if a.Connected {
			return -1
		}
		return 1
	}
	if a.Signal != b.Signal {
		return b.Signal - a.Signal
	}
	return strings.Compare(a.SSID, b.SSID)
}

var ErrInvalidWiFi = errors.New("invalid network name or password")

func ConnectWiFi(ctx context.Context, ssid, password string) error {
	if ssid == "" || len(ssid) > 32 || len(password) > 64 || strings.ContainsAny(ssid+password, "\x00\r\n") {
		return ErrInvalidWiFi
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	// Keep the password out of the process list. NetworkManager owns the saved profile.
	cmd := exec.CommandContext(ctx, "nmcli", "--wait", "45", "--ask", "device", "wifi", "connect", ssid, "private", "yes")
	cmd.Stdin = strings.NewReader(password + "\n")
	return cmd.Run()
}
