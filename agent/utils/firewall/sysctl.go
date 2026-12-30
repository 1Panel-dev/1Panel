package firewall

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

const (
	panelSysctlPath  = "/etc/sysctl.d/98-onepanel.conf"
	legacySysctlPath = "/etc/sysctl.conf"
	ipv6PingKey      = "net.ipv6.icmp.echo_ignore_all"
)

var sysctlMu sync.Mutex

type SysctlSystem interface {
	ReadFile(name string) ([]byte, error)
	WriteFile(name string, data []byte, perm os.FileMode) error
}

type LocalSysctl struct{}

func (LocalSysctl) ReadFile(name string) ([]byte, error) {
	if name == panelSysctlPath || name == legacySysctlPath {
		info, err := os.Lstat(name)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", name)
		}
	}
	return os.ReadFile(name)
}

func (LocalSysctl) WriteFile(name string, data []byte, perm os.FileMode) error {
	if name != panelSysctlPath && name != legacySysctlPath {
		return cmd.WriteFileWithOptionalSudo(name, data, perm)
	}
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, constant.DirPerm); err != nil {
		if !errors.Is(err, os.ErrPermission) {
			return err
		}
		if err := cmd.NewCommandMgr().RunWithOptionalSudo("mkdir", "-p", dir); err != nil {
			return err
		}
	}
	info, err := os.Lstat(name)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", name)
		}
		perm = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else if name == legacySysctlPath {
		return nil
	}
	tmp := filepath.Join(dir, ".98-onepanel-"+rand.Text())
	defer func() {
		if err := os.Remove(tmp); errors.Is(err, os.ErrPermission) {
			_ = cmd.NewCommandMgr().RunWithOptionalSudo("rm", "-f", tmp)
		}
	}()
	if err := os.WriteFile(tmp, data, perm); errors.Is(err, os.ErrPermission) {
		mgr := cmd.NewCommandMgr()
		if err := mgr.RunWithOptionalSudo("install", "-m", fmt.Sprintf("%04o", perm), "/dev/null", tmp); err != nil {
			return err
		}
		if err := cmd.WriteFileWithOptionalSudo(tmp, data, perm); err != nil {
			return err
		}
		return mgr.RunWithOptionalSudo("mv", "-fT", tmp, name)
	} else if err != nil {
		return err
	}
	if info != nil {
		if err := os.Chmod(tmp, perm); err != nil {
			return err
		}
	}
	return os.Rename(tmp, name)
}

func EnableIPForwarding(system SysctlSystem, ipv6 bool) error {
	key := "net.ipv4.ip_forward"
	if ipv6 {
		key = "net.ipv6.conf.all.forwarding"
	}
	return updateSysctls(system, "1", key)
}

func updateSysctls(system SysctlSystem, value string, keys ...string) error {
	// Serialize live writes too, so concurrent toggles cannot persist in reverse order.
	sysctlMu.Lock()
	defer sysctlMu.Unlock()

	data, err := system.ReadFile(panelSysctlPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read %s: %w", panelSysctlPath, err)
	}
	content := string(data)
	for _, key := range keys {
		path := "/proc/sys/" + strings.ReplaceAll(key, ".", "/")
		optional := key == ipv6PingKey
		if optional {
			if _, err := system.ReadFile(path); err != nil {
				content = setSysctl(content, key, value, false)
				continue
			}
		}
		if err := system.WriteFile(path, []byte(value), constant.FilePerm); err != nil {
			if !optional {
				return fmt.Errorf("apply %s: %w", key, err)
			}
			global.LOG.Warnf("failed to apply %s: %v", key, err)
		}
		content = setSysctl(content, key, value, true)
	}
	if content != string(data) {
		if err := system.WriteFile(panelSysctlPath, []byte(content), constant.FilePerm); err != nil {
			return fmt.Errorf("write %s: %w", panelSysctlPath, err)
		}
	}
	// sysctl --system reads the legacy file after the drop-ins.
	return clearLegacySysctls(system, keys)
}

func clearLegacySysctls(system SysctlSystem, keys []string) error {
	data, err := system.ReadFile(legacySysctlPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", legacySysctlPath, err)
	}
	content := string(data)
	var out strings.Builder
	for line := range strings.SplitAfterSeq(content, "\n") {
		lhs, rhs, ok := strings.Cut(line, "=")
		if !ok || !slices.Contains(keys, sysctlKey(lhs)) {
			out.WriteString(line)
			continue
		}
		if i := strings.IndexAny(rhs, "#;"); i >= 0 {
			out.WriteString(rhs[i:])
		}
	}
	if out.String() != content {
		if err := system.WriteFile(legacySysctlPath, []byte(out.String()), constant.FilePerm); err != nil {
			return fmt.Errorf("write %s: %w", legacySysctlPath, err)
		}
	}
	return nil
}

func sysctlKey(lhs string) string {
	return strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(lhs), "-"), "/", ".")
}

func setSysctl(content, key, value string, appendMissing bool) string {
	eol := "\n"
	if strings.Contains(content, "\r\n") {
		eol = "\r\n"
	}
	var out strings.Builder
	found := false
	for line := range strings.SplitAfterSeq(content, "\n") {
		lhs, rhs, ok := strings.Cut(line, "=")
		if !ok || sysctlKey(lhs) != key {
			out.WriteString(line)
			continue
		}
		if i := strings.IndexAny(rhs, "#;"); i >= 0 {
			out.WriteString(strings.TrimRight(rhs[i:], "\r\n") + eol)
		}
		if !found {
			out.WriteString(strings.TrimSpace(lhs) + " = " + value + eol)
			found = true
		}
	}
	if found || !appendMissing {
		return out.String()
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		out.WriteString(eol)
	}
	out.WriteString(key + " = " + value + eol)
	return out.String()
}
