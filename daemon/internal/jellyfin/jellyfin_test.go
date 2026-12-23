package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestParseDiscoveryReplyUsesSenderAddress(t *testing.T) {
	reply := []byte(`{"Address":"http://172.18.0.9:8096","Id":"abc","Name":"mediaserver"}`)
	srv, ok := parseDiscoveryReply(reply, net.ParseIP("192.168.2.102"))
	if !ok || srv.URL != "http://192.168.2.102:8096" || srv.Name != "mediaserver" {
		t.Fatalf("got %+v %v", srv, ok)
	}
	if _, ok := parseDiscoveryReply([]byte(`garbage`), net.ParseIP("10.0.0.1")); ok {
		t.Fatal("accepted garbage")
	}
}

func TestCandidateURLs(t *testing.T) {
	cases := map[string][]string{
		"192.168.2.102":           {"http://192.168.2.102:8096", "https://192.168.2.102", "http://192.168.2.102"},
		"jf.example.com:8920/ ":   {"http://jf.example.com:8920", "https://jf.example.com:8920"},
		"https://jf.example.com/": {"https://jf.example.com"},
		"media.local/jellyfin":    {"http://media.local:8096/jellyfin", "https://media.local/jellyfin", "http://media.local/jellyfin"},
		"   ":                     nil,
	}
	for in, want := range cases {
		if got := CandidateURLs(in); !reflect.DeepEqual(got, want) {
			t.Errorf("CandidateURLs(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestQuickConnectFlowSendsDeviceAuth(t *testing.T) {
	var authHeaders []string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /QuickConnect/Initiate", func(w http.ResponseWriter, r *http.Request) {
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(QuickConnect{Secret: "s3cret", Code: "123456"})
	})
	mux.HandleFunc("GET /QuickConnect/Connect", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(QuickConnect{Secret: r.URL.Query().Get("secret"), Authenticated: true})
	})
	mux.HandleFunc("POST /Users/AuthenticateWithQuickConnect", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["Secret"] != "s3cret" {
			http.Error(w, "bad secret", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(AuthResult{User: User{ID: "u1", Name: "Jasper"}, AccessToken: "tok"})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	c := New(ts.URL+"/", Device{ID: "dev1", Name: "living-room", Version: "0.1"})
	ctx := context.Background()
	qc, err := c.QuickConnectInitiate(ctx)
	if err != nil || qc.Code != "123456" {
		t.Fatalf("initiate: %+v %v", qc, err)
	}
	if st, err := c.QuickConnectState(ctx, qc.Secret); err != nil || !st.Authenticated {
		t.Fatalf("state: %+v %v", st, err)
	}
	res, err := c.AuthenticateWithQuickConnect(ctx, qc.Secret)
	if err != nil || res.AccessToken != "tok" || res.User.Name != "Jasper" {
		t.Fatalf("auth: %+v %v", res, err)
	}
	if _, err := c.AuthenticateWithQuickConnect(ctx, "wrong"); !IsUnauthorized(err) {
		t.Fatalf("expected unauthorized, got %v", err)
	}
	if h := authHeaders[0]; !strings.Contains(h, `Client="PiCouch"`) || !strings.Contains(h, `DeviceId="dev1"`) || strings.Contains(h, "Token=") {
		t.Fatalf("auth header %q", h)
	}
}

func TestScanFindsJellyfinByItsWebPort(t *testing.T) {
	jf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/System/Info/Public" {
			fmt.Fprint(w, `{"LocalAddress":"http://172.18.0.9:8096","ServerName":"mediaserver","ProductName":"Jellyfin Server","Id":"abc"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer jf.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Id":"x","ProductName":"Something else"}`)
	}))
	defer other.Close()

	_, port, _ := net.SplitHostPort(strings.TrimPrefix(jf.URL, "http://"))
	p, _ := strconv.Atoi(port)
	found := Scan(context.Background(), []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("127.0.0.2")}, p)
	if len(found) != 1 || found[0].ID != "abc" || found[0].Name != "mediaserver" || found[0].URL != "http://127.0.0.1:"+port {
		t.Errorf("found %+v", found)
	}

	_, port, _ = net.SplitHostPort(strings.TrimPrefix(other.URL, "http://"))
	p, _ = strconv.Atoi(port)
	if found := Scan(context.Background(), []net.IP{net.ParseIP("127.0.0.1")}, p); len(found) != 0 {
		t.Errorf("took a non-Jellyfin server: %+v", found)
	}
}

func TestSubnetHostsStaysWithinA24(t *testing.T) {
	_, ipn, _ := net.ParseCIDR("10.1.0.0/16")
	ipn.IP = net.ParseIP("10.1.2.3").To4()
	hosts := subnetHosts(ipn)
	if len(hosts) != 253 || hosts[0].String() != "10.1.2.1" || hosts[252].String() != "10.1.2.254" {
		t.Errorf("got %d hosts from %v to %v", len(hosts), hosts[0], hosts[len(hosts)-1])
	}
	_, public, _ := net.ParseCIDR("8.8.8.0/24")
	if len(subnetHosts(public)) != 0 {
		t.Error("scanned a public network")
	}
}

func TestSortChannelsByNumberThenName(t *testing.T) {
	chs := []Item{
		{Name: "No number"}, {Name: "Twelve", ChannelNumber: "12"}, {Name: "Five.1", ChannelNumber: "5.1"},
		{Name: "B five", ChannelNumber: "5"}, {Name: "A five", ChannelNumber: "5"}, {Name: "Two", ChannelNumber: "2"},
	}
	SortChannels(chs)
	var got []string
	for _, c := range chs {
		got = append(got, c.Name)
	}
	want := "Two,A five,B five,Five.1,Twelve,No number"
	if strings.Join(got, ",") != want {
		t.Fatalf("order = %v, want %s", got, want)
	}
}
