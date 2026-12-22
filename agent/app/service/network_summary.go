package service

import (
	"crypto/tls"
	"errors"
	"net"
	"strconv"
	"strings"
	"syscall"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/utils/re"
)

func pingSummary(output string) *dto.PingSummary {
	counts := re.PingPackets.FindStringSubmatch(output)
	if counts == nil {
		return nil
	}
	sent, e1 := strconv.Atoi(counts[1])
	received, e2 := strconv.Atoi(counts[2])
	if e1 != nil || e2 != nil || sent == 0 || received > sent {
		return nil
	}
	stats := &dto.PingSummary{Sent: sent, Received: received, Loss: 100 * float64(sent-received) / float64(sent)}
	if times := re.PingLatency.FindStringSubmatch(output); times != nil && received > 0 {
		for _, s := range times[1:] {
			if _, err := strconv.ParseFloat(s, 64); err != nil {
				return stats
			}
		}
		stats.RTT = strings.Join(times[1:], "/")
	}
	return stats
}

// Only numbered probe lines count. A header, a silent hop or exit code 0
// alone never establishes that the destination responded.
func traceSummary(output, target string) *dto.TraceSummary {
	dst := net.ParseIP(target)
	if header := re.TraceDestination.FindStringSubmatch(output); header != nil {
		dst = net.ParseIP(header[1])
	}
	summary := &dto.TraceSummary{Outcome: "unconfirmed"}
	for _, line := range strings.Split(output, "\n") {
		hop := re.TraceHop.FindStringSubmatch(line)
		if hop == nil {
			continue
		}
		n, err := strconv.Atoi(hop[1])
		if err != nil || n < 1 || strings.Contains(hop[2], "[LOCALHOST]") {
			continue
		}
		summary.Count = n
		if re.TraceUnreachable.MatchString(hop[2]) {
			summary.Outcome = "unreachable"
			continue
		}
		fields := strings.Fields(hop[2])
		if len(fields) == 0 {
			continue
		}
		if strings.HasSuffix(strings.TrimSpace(line), " reached") || (dst != nil && dst.Equal(net.ParseIP(fields[0])) && !strings.Contains(line, "!")) {
			summary.Outcome = "reached"
			return summary
		}
		summary.Outcome = "unconfirmed"
		if n >= maxTraceHops {
			summary.Outcome = "maxHops"
		}
	}
	return summary
}

func networkFailure(err error) string {
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "reset"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "unreachable"
	case errors.As(err, &dnsErr):
		return "resolution"
	case errors.As(err, &certErr):
		return "certificate"
	}
	return ""
}
