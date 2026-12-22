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
	if req.Timeout < 0 || req.Timeout > 45 {
		return errors.New("timeout (1–45 s)")
	}
	if req.Family != "" && (req.Family != "4" && req.Family != "6" || req.Type == "dns" || req.Type == "http") {
		return buserr.New("ErrDiagnosticTarget")
	}
	switch req.Type {
	case "ping", "traceroute", "tcp":
		if ip := net.ParseIP(target); ip != nil && req.Family != "" && (ip.To4() != nil) != (req.Family == "4") {
			return buserr.New("ErrDiagnosticTarget")
		}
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
	timeout := req.Timeout
	if timeout == 0 {
		switch req.Type {
		case "tcp":
			timeout = 5
		case "http":
			timeout = 15
		default:
			timeout = 45
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	start := time.Now()
	var err error
	switch req.Type {
	case "ping", "traceroute":
		err = checkNetworkCommand(ctx, req, emit, &result)
		if e, ok := err.(buserr.BusinessError); ok && e.Msg == "ErrCmdNotFound" {
			return result, err
		}
	case "dns":
		result.Output, err = queryNetworkDNS(ctx, req.Target, networkRecords[req.RecordType], req.DNSServer)
	case "tcp":
		var dialer net.Dialer
		var conn net.Conn
		conn, err = dialer.DialContext(ctx, "tcp"+req.Family, net.JoinHostPort(req.Target, strconv.Itoa(req.Port)))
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
		result.Failure = networkFailure(err)
		// Avoid echoing the full request URL (including query secrets) in errors.
		if req.Type == "http" {
			result.Error = safeHTTPError(err)
		} else {
			result.Error = err.Error()
		}
		var timeoutError net.Error
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded || (errors.As(err, &timeoutError) && timeoutError.Timeout()) {
			result.Status = "timeout"
		}
	}
	return result, nil
}

const maxTraceHops = 20

func checkNetworkCommand(ctx context.Context, req dto.NetworkCheck, emit func(string), result *dto.NetworkResult) error {
	var err error
	if req.Family != "" && net.ParseIP(req.Target) == nil {
		var addresses []net.IP
		addresses, err = net.DefaultResolver.LookupIP(ctx, "ip"+req.Family, req.Target)
		if err != nil {
			return err
		}
		if len(addresses) == 0 {
			err = &net.DNSError{Err: "no address", Name: req.Target, IsNotFound: true}
			return err
		}
		req.Target = addresses[0].String()
	}
	name := req.Type
	args := []string{"-c", strconv.Itoa(req.Count), "-W", "2", req.Target}
	_, lookupErr := exec.LookPath(name)
	if name == "traceroute" {
		args = []string{"-n", "-m", strconv.Itoa(maxTraceHops), "-q", "1", "-w", "1", req.Target}
		if errors.Is(lookupErr, exec.ErrNotFound) {
			name = "tracepath"
			args = []string{"-n", "-m", strconv.Itoa(maxTraceHops), req.Target}
			_, lookupErr = exec.LookPath(name)
		}
	}
	if errors.Is(lookupErr, exec.ErrNotFound) {
		if name == "tracepath" {
			name = "traceroute / tracepath"
		}
		return buserr.WithName("ErrCmdNotFound", name)
	}
	if lookupErr != nil {
		return lookupErr
	}
	if emit != nil {
		emit(name + "\n")
	}
	out := &networkOutput{emit: emit}
	err = cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithEnv("LC_ALL=C")).RunWithWriters(out, out, name, args...)
	raw := out.buf.String()
	result.Output = name + "\n" + raw
	if name == "ping" {
		result.Ping = pingSummary(raw)
	} else {
		result.Trace = traceSummary(raw, req.Target)
	}
	if out.truncated {
		const notice = "\n[Output truncated at 64 KiB]"
		result.Output += notice
		if emit != nil {
			emit(notice)
		}
	}

	// An exit code of 1 is expected when ping receives no replies.
	var exit *exec.ExitError
	if result.Ping != nil && result.Ping.Received == 0 && ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() == 1 {
		result.Status = "failed"
		return nil
	}
	return err
}
