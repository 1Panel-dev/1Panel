package service

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/miekg/dns"
)

// Ask the node's configured resolvers directly, bypassing hosts and search suffixes.
func queryNetworkDNS(ctx context.Context, target string, qtype uint16, server string) (string, error) {
	var err error
	if qtype == dns.TypePTR && net.ParseIP(target) != nil {
		target, err = dns.ReverseAddr(target)
		if err != nil {
			return "", err
		}
	}
	config := &dns.ClientConfig{Servers: []string{server}, Port: "53"}
	if server == "" {
		config, err = dns.ClientConfigFromFile("/etc/resolv.conf")
	}
	if err != nil {
		return "", err
	}
	if len(config.Servers) == 0 {
		return "", errors.New("resolv.conf: no nameserver")
	}
	question := new(dns.Msg).SetQuestion(dns.Fqdn(target), qtype)
	var attempts strings.Builder
	for _, server := range config.Servers {
		addr := net.JoinHostPort(server, config.Port)
		attempts.WriteString("DNS " + addr)
		reply, exchangeErr := lookupNetworkDNS(ctx, question, addr)
		if exchangeErr != nil {
			err = exchangeErr
			attempts.WriteString(" · " + err.Error() + "\n")
			if ctx.Err() != nil {
				return attempts.String(), ctx.Err()
			}
			continue
		}
		attempts.WriteString(" · " + dns.RcodeToString[reply.Rcode] + "\n")
		if reply.Rcode == dns.RcodeNameError {
			return attempts.String(), buserr.New("ErrDiagnosticNXDomain")
		}
		if reply.Rcode != dns.RcodeSuccess {
			err = errors.New(dns.RcodeToString[reply.Rcode])
			continue
		}
		output, err := networkDNSAnswers(reply.Answer, qtype)
		return attempts.String() + output, err
	}
	return attempts.String(), err
}

func lookupNetworkDNS(ctx context.Context, question *dns.Msg, addr string) (*dns.Msg, error) {
	reply, err := exchangeNetworkDNS(ctx, question, addr, "udp")
	if err == nil && reply.Truncated {
		return exchangeNetworkDNS(ctx, question, addr, "tcp")
	}
	return reply, err
}

func exchangeNetworkDNS(ctx context.Context, question *dns.Msg, addr, network string) (*dns.Msg, error) {
	client := dns.Client{Net: network, Timeout: 5 * time.Second}
	conn, err := client.DialContext(ctx, addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	// Interrupt a pending read when the drawer closes, before the I/O deadline.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	reply, _, err := client.ExchangeWithConnContext(ctx, question, conn)
	return reply, err
}

func networkDNSAnswers(answers []dns.RR, qtype uint16) (string, error) {
	var records []string
	for _, answer := range answers {
		if answer.Header().Rrtype == qtype {
			records = append(records, answer.String())
		}
	}
	if len(records) == 0 {
		return "", buserr.New("ErrDiagnosticNoRecord")
	}
	return strings.Join(records, "\n"), nil
}
