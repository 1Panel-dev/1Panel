package firewall

import (
	"fmt"
	"os"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/constant"
)

func LoadPingStatus() string {
	data, err := os.ReadFile("/proc/sys/net/ipv4/icmp_echo_ignore_all")
	if err != nil {
		return constant.StatusNone
	}
	v6Data, v6err := os.ReadFile("/proc/sys/net/ipv6/icmp/echo_ignore_all")
	if v6err != nil {
		if strings.TrimSpace(string(data)) == "1" {
			return constant.StatusEnable
		}
		return constant.StatusDisable
	}
	if strings.TrimSpace(string(data)) == "1" && strings.TrimSpace(string(v6Data)) == "1" {
		return constant.StatusEnable
	}
	return constant.StatusDisable
}

func UpdatePingStatus(enable string) error {
	if enable != "0" && enable != "1" {
		return fmt.Errorf("invalid ping status %q", enable)
	}
	return updateSysctls(LocalSysctl{}, enable, "net.ipv4.icmp_echo_ignore_all", ipv6PingKey)
}
