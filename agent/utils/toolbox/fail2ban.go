package toolbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/1Panel-dev/1Panel/agent/utils/controller"
	"github.com/1Panel-dev/1Panel/agent/utils/firewall/lifecycle"
)

type Fail2ban struct {
	CheckNftables func() error
}

const defaultPath = "/etc/fail2ban/jail.local"

type FirewallClient interface {
	Status() (bool, bool, bool)
	Version() (string, error)
	Operate(operate string) error
	OperateSSHD(operate, ip string) error
}

func NewFail2Ban() (*Fail2ban, error) {
	client := &Fail2ban{CheckNftables: sync.OnceValue(CheckFail2BanNftables)}
	isExist, _ := controller.CheckExist("fail2ban.service")
	if isExist {
		if _, err := os.Lstat(defaultPath); errors.Is(err, os.ErrNotExist) {
			if err := client.initLocalFile(); err != nil {
				return nil, err
			}
			if err := controller.HandleRestart("fail2ban.service"); err != nil {
				global.LOG.Errorf("restart fail2ban failed, err: %v", err)
				return nil, err
			}
		} else if err != nil {
			return nil, err
		}
	}
	return client, nil
}

func (f *Fail2ban) Status() (bool, bool, bool) {
	isEnable, _ := controller.CheckEnable("fail2ban.service")
	isActive, _ := controller.CheckActive("fail2ban.service")
	isExist, _ := controller.CheckExist("fail2ban.service")

	return isEnable, isActive, isExist
}

func (f *Fail2ban) Version() string {
	stdout, err := cmd.NewCommandMgr(cmd.WithTimeout(20*time.Second)).RunWithStdout("fail2ban-client", "--version")
	if err != nil {
		global.LOG.Errorf("load the fail2ban version failed, %v", err)
		return "-"
	}
	return strings.TrimPrefix(strings.TrimSpace(stdout), "Fail2Ban v")
}

func (f *Fail2ban) Operate(operate string) error {
	switch operate {
	case "start", "restart", "stop", "enable", "disable":
		if err := controller.Handle(operate, "fail2ban.service"); err != nil {
			return fmt.Errorf("%s the fail2ban.service failed, err: %v", operate, err)
		}
		return nil
	case "reload":
		if err := cmd.NewCommandMgr().Run("fail2ban-client", "reload"); err != nil {
			return fmt.Errorf("fail2ban-client reload, %v", err)
		}
		return nil
	default:
		return fmt.Errorf("not support such operation: %v", operate)
	}
}

func (f *Fail2ban) ReBanIPs(ips []string) error {
	ipItems, _ := f.ListBanned()
	stdout, err := cmd.NewCommandMgr(cmd.WithTimeout(10*time.Minute)).RunWithStdout("fail2ban-client", "unban", "--all")
	if err != nil {
		if len(ipItems) != 0 {
			args := append([]string{"set", "sshd", "banip"}, ipItems...)
			stdout1, err := cmd.NewCommandMgr(cmd.WithTimeout(10*time.Minute)).RunWithStdout("fail2ban-client", args...)
			if err != nil {
				global.LOG.Errorf("rebanip after fail2ban-client unban --all failed, err: %s", stdout1)
			}
		}
		return fmt.Errorf("fail2ban-client unban --all failed, err: %s", stdout)
	}
	if len(ips) == 0 {
		return nil
	}
	args := append([]string{"set", "sshd", "banip"}, ips...)
	stdout, err = cmd.NewCommandMgr(cmd.WithTimeout(10*time.Minute)).RunWithStdout("fail2ban-client", args...)
	if err != nil {
		return fmt.Errorf("handle `fail2ban-client set sshd banip %s` failed, err: %s", strings.Join(ips, " "), stdout)
	}
	return nil
}

func (f *Fail2ban) ListBanned() ([]string, error) {
	var lists []string
	stdout, err := cmd.NewCommandMgr(cmd.WithTimeout(20*time.Second)).RunWithStdout("fail2ban-client", "status", "sshd")
	if err != nil {
		return lists, err
	}
	for _, line := range strings.Split(strings.Trim(stdout, "\n"), "\n") {
		itemList := strings.Split(line, "Banned IP list:")
		if len(itemList) != 2 {
			continue
		}

		ips := strings.Fields(itemList[1])
		for _, item := range ips {
			if len(item) != 0 {
				lists = append(lists, item)
			}
		}
		break
	}
	return lists, nil
}

func (f *Fail2ban) ListIgnore() ([]string, error) {
	var lists []string
	stdout, err := cmd.NewCommandMgr(cmd.WithTimeout(20*time.Second)).RunWithStdout("fail2ban-client", "get", "sshd", "ignoreip")
	if err != nil {
		return lists, err
	}
	stdout = strings.ReplaceAll(stdout, "|", "")
	stdout = strings.ReplaceAll(stdout, "`", "")
	stdout = strings.ReplaceAll(stdout, "\n", "")
	addrs := strings.Split(stdout, "-")
	for _, addr := range addrs {
		if !strings.HasPrefix(addr, " ") {
			continue
		}
		lists = append(lists, strings.ReplaceAll(addr, " ", ""))
	}
	return lists, nil
}

func CheckFail2BanNftables() error {
	path := filepath.Join(filepath.Dir(defaultPath), "action.d", "nftables.conf")
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return buserr.WithName("ErrFileNotFound", path)
	}
	client, err := lifecycle.NewClient(lifecycle.ProviderNftables)
	if err != nil {
		return buserr.WithName("ErrCmdNotFound", "nft")
	}
	if active, err := client.Status(); err != nil || !active {
		return buserr.WithName("ErrBanAction", lifecycle.ProviderNftables)
	}
	return nil
}

func (f *Fail2ban) initLocalFile() error {
	initFile := `#DEFAULT-START
[DEFAULT]
bantime = 600
findtime = 300
maxretry = 5
banaction = $banaction
action = %(action_mwl)s
#DEFAULT-END

[sshd]
ignoreip = 127.0.0.1/8
enabled = true
filter = sshd
journalmatch = _SYSTEMD_UNIT=ssh.service + _SYSTEMD_UNIT=sshd.service + _COMM=sshd + _COMM=sshd-session
port = 22
maxretry = 5
findtime = 300
bantime = 600
banaction = $banaction
action = %(action_mwl)s
logpath = $logpath`

	provider, _ := repo.NewISettingRepo().GetValueByKey(constant.FirewallSystemBackendKey)
	banaction := "iptables-allports"
	if strings.TrimSpace(provider) == lifecycle.ProviderNftables && f.CheckNftables() == nil {
		banaction = "nftables[type=allports]"
	} else if active, _ := controller.CheckActive("firewalld"); active {
		banaction = "firewallcmd-ipset"
	} else {
		client, err := lifecycle.NewClient("ufw")
		if err != nil && !errors.Is(err, lifecycle.ErrNotInstalled) {
			return err
		}
		if err == nil {
			active, err := client.Status()
			if err != nil {
				return err
			}
			if active {
				banaction = "ufw"
			}
		}
	}
	if banaction == "iptables-allports" && !cmd.Which("iptables") {
		if err := f.CheckNftables(); err != nil {
			return err
		}
		banaction = "nftables[type=allports]"
	}
	initFile = strings.ReplaceAll(initFile, "$banaction", banaction)

	logPath := ""
	if _, err := os.Stat("/var/log/secure"); err == nil {
		logPath = "/var/log/secure"
	} else {
		logPath = "/var/log/auth.log"
	}
	initFile = strings.ReplaceAll(initFile, "$logpath", logPath)
	if err := os.WriteFile(defaultPath, []byte(initFile), 0640); err != nil {
		return err
	}
	return nil
}
