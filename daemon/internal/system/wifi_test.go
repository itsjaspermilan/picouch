package system

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNetworks(t *testing.T) {
	got := networks(`:94:WPA2:Living:room\5
*:48:WPA2:Living:room\5
:42::Guest
:82::Guest
:90:WPA2 802.1X:Office
:99:WPA2:
:60:WPA2 WPA3:Home
`)
	want := []Network{
		{SSID: `Living:room\5`, Signal: 48, Connected: true, Secured: true},
		{SSID: "Guest", Signal: 82},
		{SSID: "Home", Signal: 60, Secured: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("networks = %+v, want %+v", got, want)
	}
}

func TestConnectWiFiPasswordOnStdin(t *testing.T) {
	dir := t.TempDir()
	const fake = `#!/bin/sh
case "$*" in *secret*) exit 1;; esac
IFS= read -r password
[ "$password" = 'secret $:*\!' ]
`
	if err := os.WriteFile(filepath.Join(dir, "nmcli"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if err := ConnectWiFi(t.Context(), "Home", `secret $:*\!`); err != nil {
		t.Fatal(err)
	}
	if err := ConnectWiFi(t.Context(), "Home", "one\ntwo"); err != ErrInvalidWiFi {
		t.Fatalf("multi-line password: %v", err)
	}
}
