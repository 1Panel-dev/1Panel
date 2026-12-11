package service

import (
	"slices"
	"strings"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/utils/re"
	"github.com/docker/docker/api/types/container"
)

func TestPageComposeRecords(t *testing.T) {
	const (
		early  = "2026-12-01 01:00:00"
		middle = "2026-12-02 01:00:00"
		late   = "2026-12-03 01:00:00"
	)
	rows := []dto.ComposeInfo{
		{Name: "echo", CreatedAt: middle, RunningCount: 2, ContainerCount: 4},
		{Name: "pin-z", CreatedAt: early, IsPinned: true, RunningCount: 1, ContainerCount: 1},
		{Name: "charlie", CreatedAt: late, CreatedBy: "Apps", RunningCount: 1, ContainerCount: 3},
		{Name: "delta", CreatedAt: early},
		{Name: "alpha", CreatedAt: middle, RunningCount: 2, ContainerCount: 2},
		{Name: "Bravo", CreatedAt: late, ContainerCount: 3},
		{Name: "pin-a", CreatedAt: late, IsPinned: true, ContainerCount: 1},
	}
	check := func(t *testing.T, rows []dto.ComposeInfo, req dto.PageCompose, wantTotal int64, wantNames string) {
		t.Helper()
		total, page := pageComposeRecords(slices.Clone(rows), req)
		names := make([]string, 0, len(page))
		for _, row := range page {
			names = append(names, row.Name)
		}
		if total != wantTotal || !slices.Equal(names, strings.Fields(wantNames)) {
			t.Fatalf("total=%d, names=%v; want total=%d, names=%s", total, names, wantTotal, wantNames)
		}
	}
	const defaultNames = "pin-a pin-z Bravo charlie alpha echo delta"
	for _, tt := range []struct{ name, field, order, want string }{
		{"default", "", "", defaultNames},
		{"name ascending", "name", "ascending", "pin-a pin-z Bravo alpha charlie delta echo"},
		{"name descending", "name", "descending", "pin-z pin-a echo delta charlie alpha Bravo"},
		{"creation time ascending", "createdAt", "ascending", "pin-z pin-a delta alpha echo Bravo charlie"},
		{"creation time descending", "createdAt", "descending", defaultNames},
		{"state ascending", "state", "ascending", "pin-a pin-z Bravo delta charlie echo alpha"},
		{"state descending", "state", "descending", "pin-z pin-a alpha charlie echo Bravo delta"},
		{"missing direction", "name", "", defaultNames},
		{"unknown direction", "name", "desc", defaultNames},
		{"cleared direction", "name", "null", defaultNames},
		{"unknown field", "status", "ascending", defaultNames},
	} {
		t.Run(tt.name, func(t *testing.T) {
			check(t, rows, dto.PageCompose{
				SearchWithPage: dto.SearchWithPage{PageInfo: dto.PageInfo{Page: 1, PageSize: len(rows)}},
				OrderBy:        tt.field,
				Order:          tt.order,
			}, int64(len(rows)), tt.want)
		})
	}
	t.Run("ties across pages", func(t *testing.T) {
		req := dto.PageCompose{
			SearchWithPage: dto.SearchWithPage{PageInfo: dto.PageInfo{Page: 1, PageSize: 3}},
			OrderBy:        "createdAt",
			Order:          "descending",
		}
		check(t, rows, req, 7, "pin-a pin-z Bravo")
		reversed := slices.Clone(rows)
		slices.Reverse(reversed)
		req.Page++
		check(t, reversed, req, 7, "charlie alpha echo")
	})
	t.Run("filters and pagination", func(t *testing.T) {
		req := dto.PageCompose{
			SearchWithPage: dto.SearchWithPage{
				PageInfo:        dto.PageInfo{Page: 2, PageSize: 2},
				Info:            "a",
				ExcludeAppStore: true,
			},
			OrderBy: "state",
			Order:   "ascending",
		}
		check(t, rows, req, 4, "delta alpha")
		req.Page = 4
		check(t, rows, req, 4, "")
		req.Info = "missing"
		check(t, rows, req, 0, "")
	})
}

func TestLoadComposeProjectNameForLog(t *testing.T) {
	list := []container.Summary{
		{Labels: map[string]string{
			composeProjectLabel: "openclaw",
			composeConfigLabel:  "/opt/1panel/apps/openclaw/OpenClaw/docker-compose.yml",
		}},
		{Labels: map[string]string{
			composeProjectLabel: "openclaw",
			composeConfigLabel:  "/opt/1panel/apps/openclaw/OpenClaw/docker-compose.yml",
		}},
		{Labels: map[string]string{
			composeProjectLabel: "demo",
			composeConfigLabel:  "/opt/1panel/docker/compose/demo/docker-compose.yml,/opt/1panel/docker/compose/demo/override.yml",
		}},
	}
	tests := []struct {
		name        string
		inputName   string
		composePath string
		want        string
	}{
		{name: "display name differs in case", inputName: "OpenClaw", composePath: "/opt/1panel/apps/openclaw/OpenClaw/docker-compose.yml", want: "openclaw"},
		{name: "project name matches", inputName: "demo", composePath: "/opt/1panel/docker/compose/demo/docker-compose.yml", want: "demo"},
		{name: "multiple compose files", inputName: "Demo", composePath: "/opt/1panel/docker/compose/demo/docker-compose.yml", want: "demo"},
		{name: "no matching container", inputName: "other", composePath: "/opt/1panel/apps/other/docker-compose.yml", want: "other"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := loadComposeProjectNameForLog(list, tt.inputName, tt.composePath)
			if err != nil {
				t.Fatalf("loadComposeProjectNameForLog(%q, %q) returned error: %v", tt.inputName, tt.composePath, err)
			}
			if got != tt.want {
				t.Fatalf("loadComposeProjectNameForLog(%q, %q) = %q, want %q", tt.inputName, tt.composePath, got, tt.want)
			}
		})
	}
}

func TestLoadComposeProjectNameForLogSharedComposeFile(t *testing.T) {
	re.Init()
	const composePath = "/opt/1panel/apps/openclaw/OpenClaw/docker-compose.yml"
	openclaw := container.Summary{Labels: map[string]string{
		composeProjectLabel: "openclaw",
		composeConfigLabel:  composePath,
	}}
	sandbox := container.Summary{Labels: map[string]string{
		composeProjectLabel: "sandbox",
		composeConfigLabel:  composePath,
	}}
	orders := map[string][]container.Summary{
		"openclaw first": {openclaw, sandbox},
		"sandbox first":  {sandbox, openclaw},
	}
	for order, list := range orders {
		t.Run(order, func(t *testing.T) {
			// The display name normalizes to one of the projects.
			got, err := loadComposeProjectNameForLog(list, "OpenClaw", composePath)
			if err != nil || got != "openclaw" {
				t.Fatalf("display name: got %q, %v, want %q", got, err, "openclaw")
			}
			// An exact project name selects that project.
			got, err = loadComposeProjectNameForLog(list, "sandbox", composePath)
			if err != nil || got != "sandbox" {
				t.Fatalf("project name: got %q, %v, want %q", got, err, "sandbox")
			}
			// A name that matches neither project is ambiguous.
			got, err = loadComposeProjectNameForLog(list, "My App", composePath)
			if err == nil {
				t.Fatalf("ambiguous name: got %q, want an error", got)
			}
		})
	}
}
