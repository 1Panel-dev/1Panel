package re

import "regexp"

var (
	NetworkIPv4Shape = regexp.MustCompile(`^(?:[0-9]+\.){3}[0-9]+$`)
	NetworkHostLabel = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	NetworkDNSLabel  = regexp.MustCompile(`^[a-zA-Z0-9_](?:[a-zA-Z0-9_-]{0,61}[a-zA-Z0-9_])?$`)
)

var (
	PingPackets      = regexp.MustCompile(`(?m)^([0-9]+) packets transmitted,\s*([0-9]+) (?:packets )?received\b`)
	PingLatency      = regexp.MustCompile(`min/avg/max(?:/\w+)?\s*=\s*([0-9.]+)/([0-9.]+)/([0-9.]+)`)
	TraceDestination = regexp.MustCompile(`(?m)^traceroute6? to .*?\(([^)]+)\)`)
	TraceHop         = regexp.MustCompile(`^\s*(\d+)\??:?\s+(.+)$`)
	TraceUnreachable = regexp.MustCompile(`(?:^|\s)!(?:[HNPXASU]|\d+)(?:\s|$)`)
)
