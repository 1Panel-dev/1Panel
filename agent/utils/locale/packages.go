package locale

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
)

// Repository output can contain credentials. Bound stdout and discard diagnostics.
type packageBuffer struct{ data bytes.Buffer }

func (b *packageBuffer) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 8<<20 {
		return 0, errors.New("package output too large")
	}
	return b.data.Write(p)
}

func packageOutput(executor *cmd.CommandHelper, program string, args ...string) (string, error) {
	var out packageBuffer
	if err := executor.RunWithWriters(&out, io.Discard, program, args...); err != nil {
		return "", ErrTransaction
	}
	return out.data.String(), nil
}

var rpmBuild = regexp.MustCompile(`^[a-zA-Z0-9._+~^]+-[a-zA-Z0-9._+~^]+\.[a-zA-Z0-9_]+$`)

func installRPM(ctx context.Context, name, pkg string) error {
	executor := cmd.NewCommandMgr(cmd.WithContext(ctx), cmd.WithEnv("LC_ALL=C"))
	// Request the exact build matching the installed glibc, also on the second run.
	build, err := packageOutput(executor, "rpm", "-q", "--qf", "%{VERSION}-%{RELEASE}.%{ARCH}\n", "glibc")
	build = strings.TrimSpace(build)
	if err != nil || !rpmBuild.MatchString(build) {
		return ErrTransaction
	}
	// Restrict every repository during both the RPM test and the real transaction.
	// Clear inherited include lists first because DNF appends list options.
	args := []string{"-y", "--setopt=install_weak_deps=False", "--setopt=obsoletes=False", "--setopt=*.gpgcheck=True",
		"--setopt=*.includepkgs=", "--setopt=*.includepkgs=" + pkg, "install", pkg + "-" + build}
	plan, err := packageOutput(executor, "dnf", append([]string{"--setopt=tsflags=test"}, args...)...)
	if err != nil || !singleRPMInstall(plan, pkg) {
		return ErrTransaction
	}
	return installAndVerify(ctx, name, "dnf", args...)
}

// DNF 4 and 5 format the summary differently. Reject any additional action.
func singleRPMInstall(plan, pkg string) bool {
	found, summary, install := false, false, false
	for line := range strings.SplitSeq(plan, "\n") {
		line = strings.TrimSpace(line)
		if !summary {
			if strings.HasPrefix(line, pkg+" ") || line == pkg {
				found = true
			}
			summary = strings.TrimSuffix(line, ":") == "Transaction Summary"
			continue
		}
		if line == "" || strings.Trim(line, "=") == "" {
			if install {
				return found
			}
			continue
		}
		fields := strings.Fields(line)
		if install || len(fields) != 3 || (fields[0] != "Install" && fields[0] != "Installing:") || fields[1] != "1" || !strings.EqualFold(fields[2], "package") {
			return false
		}
		install = true
	}
	return found && install
}
