package service

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/1Panel-dev/1Panel/agent/utils/re"
	"github.com/miekg/dns"
)

var networkSlots = make(chan struct{}, 4)

type networkOutput struct {
	sync.Mutex
	// Embedding bytes.Buffer would let io.Copy bypass Write via ReadFrom.
	buf       bytes.Buffer
	truncated bool
	emit      func(string)
}

func (b *networkOutput) Write(p []byte) (int, error) {
	b.Lock()
	defer b.Unlock()
	n := len(p)
	const limit = 64 << 10
	remaining := limit - b.buf.Len()
	if n > remaining {
		b.truncated = true
		p = p[:remaining]
	}
	if len(p) > 0 {
		b.buf.Write(p)
		if b.emit != nil {
			b.emit(string(p))
		}
	}
	return n, nil
}

var networkRecords = map[string]uint16{
	"A": dns.TypeA, "AAAA": dns.TypeAAAA, "TXT": dns.TypeTXT, "CNAME": dns.TypeCNAME, "NS": dns.TypeNS, "MX": dns.TypeMX,
	"PTR": dns.TypePTR, "CAA": dns.TypeCAA, "SRV": dns.TypeSRV,
}

func validNetworkName(name string, record bool) bool {
	name = strings.TrimSuffix(name, ".")
	if name == "" || len(name) > 253 {
		return false
	}
	if net.ParseIP(name) != nil {
		return !record
	}
	if re.NetworkIPv4Shape.MatchString(name) {
		return false
	}
	label := re.NetworkHostLabel
	if record {
		label = re.NetworkDNSLabel
	}
	for _, part := range strings.Split(name, ".") {
		if !label.MatchString(part) {
			return false
		}
	}
	return true
}

func ValidateNetworkCheck(req dto.NetworkCheck) error {
	target := strings.TrimSpace(req.Target)
	if target == "" || len(target) > 2048 {
		return buserr.New("ErrDiagnosticTarget")
	}
	switch req.Type {
	case "ping", "traceroute", "tcp":
		if req.Type == "tcp" && (req.Port < 1 || req.Port > 65535) {
			return errors.New("port (1–65535)")
		}
		if !validNetworkName(target, false) {
			return buserr.New("ErrDiagnosticTarget")
		}
		if req.Type == "ping" && (req.Count < 1 || req.Count > 20) {
			return errors.New("count (1–20)")
		}
	case "dns":
		if req.DNSServer != "" && net.ParseIP(req.DNSServer) == nil {
			return buserr.New("ErrDiagnosticTarget")
		}
		if !validNetworkName(target, true) && !(req.RecordType == "PTR" && net.ParseIP(target) != nil) {
			return buserr.New("ErrDiagnosticTarget")
		}
		if _, ok := networkRecords[req.RecordType]; !ok {
			return errors.New("recordType")
		}
	case "http":
		u, err := url.Parse(target)
		if err != nil || strings.ContainsAny(target, " \\") || !validNetworkURL(u) {
			return buserr.New("ErrDiagnosticTarget")
		}
	default:
		return errors.New("type")
	}
	return nil
}

func CheckNetwork(ctx context.Context, req dto.NetworkCheck, emit func(string)) (dto.NetworkResult, error) {
	result := dto.NetworkResult{Status: "completed"}
	req.Target = strings.TrimSpace(req.Target)
	select {
	case networkSlots <- struct{}{}:
		defer func() { <-networkSlots }()
	default:
		return result, buserr.New("ErrDiagnosticBusy")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	start := time.Now()
	var err error
	switch req.Type {
	case "ping", "traceroute":
		name := req.Type
		args := []string{"-c", strconv.Itoa(req.Count), "-W", "2", req.Target}
		_, lookupErr := exec.LookPath(name)
		if name == "traceroute" {
			args = []string{"-n", "-m", "20", "-q", "1", "-w", "1", req.Target}
			if errors.Is(lookupErr, exec.ErrNotFound) {
				name = "tracepath"
				args = []string{"-n", "-m", "20", req.Target}
				_, lookupErr = exec.LookPath(name)
			}
		}
		if errors.Is(lookupErr, exec.ErrNotFound) {
			if name == "tracepath" {
				name = "traceroute / tracepath"
			}
			return result, buserr.WithName("ErrCmdNotFound", name)
		}
		if lookupErr != nil {
			return result, lookupErr
		}
		out := &networkOutput{emit: emit}
		err = cmd.NewCommandMgr(cmd.WithContext(ctx)).RunWithWriters(out, out, name, args...)
		result.Output = name + "\n" + out.buf.String()
		if out.truncated {
			result.Output += "\n[Output truncated at 64 KiB]"
		}
	case "dns":
		result.Output, err = queryNetworkDNS(ctx, req.Target, networkRecords[req.RecordType], req.DNSServer)
	case "tcp":
		dialer := net.Dialer{Timeout: 5 * time.Second}
		var conn net.Conn
		conn, err = dialer.DialContext(ctx, "tcp", net.JoinHostPort(req.Target, strconv.Itoa(req.Port)))
		if err == nil {
			result.Output = "TCP " + conn.RemoteAddr().String()
			_ = conn.Close()
		}
	case "http":
		err = checkNetworkHTTP(ctx, req, &result)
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
