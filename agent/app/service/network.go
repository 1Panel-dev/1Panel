package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

var networkSlots = make(chan struct{}, 4)
var networkHost = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9.-]*[a-zA-Z0-9.])?$`)

type networkOutput struct {
	sync.Mutex
	bytes.Buffer
	truncated bool
}

func (b *networkOutput) Write(p []byte) (int, error) {
	b.Lock()
	defer b.Unlock()
	n := len(p)
	if len(p) > 65536-b.Len() {
		b.truncated = true
	}
	if remaining := 65536 - b.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		_, _ = b.Buffer.Write(p)
	}
	return n, nil
}

func ValidateNetworkCheck(req dto.NetworkCheck) error {
	req.Target = strings.TrimSpace(req.Target)
	if req.Target == "" || len(req.Target) > 2048 {
		return fmt.Errorf("invalid target")
	}
	switch req.Type {
	case "ping", "traceroute", "dns":
		if len(req.Target) > 253 || (net.ParseIP(req.Target) == nil && !networkHost.MatchString(req.Target)) {
			return fmt.Errorf("invalid host")
		}
	case "http":
		u, err := url.Parse(req.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
			return fmt.Errorf("invalid HTTP URL")
		}
	default:
		return fmt.Errorf("invalid diagnostic type")
	}
	if req.Type == "ping" && (req.Count < 1 || req.Count > 20) {
		return fmt.Errorf("ping count must be between 1 and 20")
	}
	if req.Type == "dns" && req.RecordType != "A" && req.RecordType != "CNAME" && req.RecordType != "MX" && req.RecordType != "NS" && req.RecordType != "TXT" {
		return fmt.Errorf("invalid DNS record type")
	}
	return nil
}

func CheckNetwork(ctx context.Context, req dto.NetworkCheck) (dto.NetworkResult, error) {
	result := dto.NetworkResult{Status: "completed"}
	req.Target = strings.TrimSpace(req.Target)
	select {
	case networkSlots <- struct{}{}:
		defer func() { <-networkSlots }()
	default:
		return result, fmt.Errorf("network diagnostics are busy")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	start := time.Now()
	var err error
	switch req.Type {
	case "ping", "traceroute":
		name := "ping"
		args := []string{"-c", strconv.Itoa(req.Count), "-W", "2", req.Target}
		if req.Type == "traceroute" {
			name = "traceroute"
			args = []string{"-n", "-m", "20", "-q", "1", "-w", "1", req.Target}
			if _, e := exec.LookPath(name); errors.Is(e, exec.ErrNotFound) {
				name = "tracepath"
				args = []string{"-n", "-m", "20", req.Target}
			}
		}
		if _, e := exec.LookPath(name); e != nil {
			if errors.Is(e, exec.ErrNotFound) {
				return result, fmt.Errorf("required command %s is not installed", name)
			}
			return result, e
		}
		out := &networkOutput{}
		err = cmd.NewCommandMgr(cmd.WithContext(ctx)).RunWithWriters(out, out, name, args...)
		result.Output = name + "\n" + out.String()
		if out.truncated {
			result.Output += "\n[Output truncated at 64 KiB]"
		}
	case "dns":
		resolver := net.DefaultResolver
		var records []string
		switch req.RecordType {
		case "A":
			var addresses []net.IP
			addresses, err = resolver.LookupIP(ctx, "ip4", req.Target)
			for _, address := range addresses {
				records = append(records, address.String())
			}

		case "CNAME":
			var v string
			v, err = resolver.LookupCNAME(ctx, req.Target)
			if err == nil {
				records = []string{v}
			}
		case "TXT":
			records, err = resolver.LookupTXT(ctx, req.Target)
		case "MX":
			var values []*net.MX
			values, err = resolver.LookupMX(ctx, req.Target)
			for _, v := range values {
				records = append(records, fmt.Sprintf("%d %s", v.Pref, v.Host))
			}
		case "NS":
			var values []*net.NS
			values, err = resolver.LookupNS(ctx, req.Target)
			for _, v := range values {
				records = append(records, v.Host)
			}
		}
		result.Output = strings.Join(records, "\n")
		if err == nil && len(records) == 0 {
			err = fmt.Errorf("no records found")
		}
	case "http":
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = nil
		transport.MaxResponseHeaderBytes = 65536
		defer transport.CloseIdleConnections()
		client := http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		request, e := http.NewRequestWithContext(ctx, http.MethodGet, req.Target, nil)
		if e != nil {
			return result, e
		}
		response, e := client.Do(request)
		err = e
		if response != nil {
			defer response.Body.Close()
			var out strings.Builder
			out.WriteString(response.Status + "\n")
			_ = response.Header.Write(&out)
			result.Output = out.String()
		}
	}
	result.Duration = time.Since(start).Milliseconds()
	if err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		var timeoutError net.Error
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded || (errors.As(err, &timeoutError) && timeoutError.Timeout()) {
			result.Status = "timeout"
		}
	}
	return result, nil
}
