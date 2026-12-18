package service

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/miekg/dns"
)

func TestNetworkDiagnosticValidation(t *testing.T) {
	for _, tc := range []struct {
		kind, target string
		valid        bool
	}{
		{"ping", "999.0.0.1", false}, {"http", "https://例子.com", true}, {"ping", "2001:db8::1", true}, {"ping", "a..b", false}, {"ping", "bad-.test", false},
		{"traceroute", strings.Repeat("a", 64) + ".test", false}, {"traceroute", "-option", false},
		{"dns", "_dmarc.example.com.", true}, {"dns", "192.0.2.1", false}, {"dns", "::1", false},
		{"http", "https://[::1]:8443/path?q=1", true}, {"http", "https://example.com:0", false},
		{"http", "https://example.com:99999", false}, {"http", "https://user@example.com", false},
	} {
		err := ValidateNetworkCheck(dto.NetworkCheck{Type: tc.kind, Target: tc.target, Count: 4, RecordType: "AAAA"})
		if (err == nil) != tc.valid {
			t.Errorf("unexpected validation for %s %s", tc.kind, tc.target)
		}
	}
	for _, count := range []int{0, 21} {
		if ValidateNetworkCheck(dto.NetworkCheck{Type: "ping", Count: count, Target: "localhost"}) == nil {
			t.Errorf("accepted count %d", count)
		}
	}
}

func TestNetworkDiagnosticDNS(t *testing.T) {
	var answers []dns.RR
	for _, line := range []string{"example.test. 60 IN A 192.0.2.1", "example.test. 60 IN AAAA 2001:db8::1"} {
		rr, err := dns.NewRR(line)
		if err != nil {
			t.Fatal(err)
		}
		answers = append(answers, rr)
	}
	if _, err := networkDNSAnswers(answers, dns.TypeCNAME); err == nil {
		t.Fatal("address interpreted as CNAME")
	}
	out, err := networkDNSAnswers(answers, dns.TypeAAAA)
	if err != nil || !strings.Contains(out, "2001:db8::1") || strings.Contains(out, "192.0.2.1") {
		t.Fatal("unexpected AAAA answer", out)
	}
}

func TestNetworkDiagnosticHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "" {
			t.Error("unexpected automatic encoding")
		}
		w.Header().Set("Location", "/next")
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusFound)
	}))
	defer server.Close()
	req := dto.NetworkCheck{Type: "http", Target: server.URL}
	result, err := CheckNetwork(context.Background(), req, nil)
	if err != nil || result.StatusCode != 302 || result.Protocol != "HTTP/1.1" || !strings.Contains(result.Output, "Content-Encoding: gzip") || !strings.Contains(result.Output, "Content-Length: 0") {
		t.Fatalf("%+v %v", result, err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	result, err = CheckNetwork(ctx, req, nil)
	if err != nil || result.Status != "timeout" {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestNetworkDiagnosticMissingCommand(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := CheckNetwork(context.Background(), dto.NetworkCheck{Type: "traceroute", Target: "localhost"}, nil)
	e, ok := err.(buserr.BusinessError)
	if !ok || e.Msg != "ErrCmdNotFound" || e.Map["name"] != "traceroute / tracepath" {
		t.Fatal("expected both alternatives")
	}
}

func TestNetworkDiagnosticBusy(t *testing.T) {
	for i := 0; i < cap(networkSlots); i++ {
		networkSlots <- struct{}{}
		defer func() { <-networkSlots }()
	}
	_, err := CheckNetwork(context.Background(), dto.NetworkCheck{Type: "ping", Target: "localhost", Count: 1}, nil)
	if e, ok := err.(buserr.BusinessError); !ok || e.Msg != "ErrDiagnosticBusy" {
		t.Fatal("expected busy error")
	}
}

func TestNetworkDiagnosticDNSCancellation(t *testing.T) {
	server, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		query := new(dns.Msg).SetQuestion("example.test.", dns.TypeAAAA)
		_, err := exchangeNetworkDNS(ctx, query, server.LocalAddr().String(), "udp")
		done <- err
	}()
	if err := server.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := server.ReadFrom(make([]byte, 512)); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected cancellation")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("DNS read still blocked after cancellation")
	}
}

func TestNetworkDiagnosticTCP(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	req := dto.NetworkCheck{Type: "tcp", Target: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}
	r, err := CheckNetwork(context.Background(), req, nil)
	if err != nil || r.Status != "completed" || !strings.Contains(r.Output, listener.Addr().String()) {
		t.Fatalf("%+v %v", r, err)
	}
	for _, port := range []int{0, 65536} {
		req.Port = port
		if ValidateNetworkCheck(req) == nil {
			t.Fatalf("accepted port %d", port)
		}
	}
}

func TestNetworkDiagnosticRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/end" {
			if r.Referer() != "" {
				t.Error("unexpected referrer")
			}
			time.Sleep(5 * time.Millisecond)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		path := "/end"
		if r.URL.Path == "/loop" {
			path = "/loop"
		}
		http.Redirect(w, r, path, http.StatusFound)
	}))
	defer server.Close()
	req := dto.NetworkCheck{Type: "http", Target: server.URL, FollowRedirects: true}
	r, err := CheckNetwork(context.Background(), req, nil)
	if err != nil || r.StatusCode != 204 || len(r.Hops) != 2 || r.Hops[0].StatusCode != 302 || r.Hops[1].TTFB < 4 {
		t.Fatalf("%+v %v", r, err)
	}
	req.Target += "/loop"
	r, err = CheckNetwork(context.Background(), req, nil)
	if err != nil || r.Status != "failed" || len(r.Hops) != 6 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestNetworkDiagnosticResolver(t *testing.T) {
	req := dto.NetworkCheck{Type: "dns", RecordType: "PTR", Target: "192.0.2.1", DNSServer: "2001:db8::1"}
	if ValidateNetworkCheck(req) != nil {
		t.Fatal("rejected PTR with IPv6 DNS server")
	}
	req.DNSServer = "not-an-ip"
	if ValidateNetworkCheck(req) == nil {
		t.Fatal("invalid DNS server accepted")
	}
}

func TestNetworkDiagnosticOutputLimit(t *testing.T) {
	var live strings.Builder
	output := networkOutput{emit: func(chunk string) { live.WriteString(chunk) }}
	for _, chunk := range []string{"first\n", strings.Repeat("x", 65536), "last"} {
		if n, err := output.Write([]byte(chunk)); n != len(chunk) || err != nil {
			t.Fatal("unexpected write result")
		}
	}
	if !output.truncated || live.Len() != 65536 || live.String() != output.buf.String() {
		t.Fatal("stream and final output should share the same limit")
	}
}
