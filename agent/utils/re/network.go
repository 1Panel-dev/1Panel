package re

import "regexp"

var (
	NetworkIPv4Shape = regexp.MustCompile(`^(?:[0-9]+\.){3}[0-9]+$`)
	NetworkHostLabel = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	NetworkDNSLabel  = regexp.MustCompile(`^[a-zA-Z0-9_](?:[a-zA-Z0-9_-]{0,61}[a-zA-Z0-9_])?$`)
)
