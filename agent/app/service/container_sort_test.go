package service

import (
	"slices"
	"testing"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
)

func TestContainerListSort(t *testing.T) {
	records := []dto.ContainerInfo{
		{Name: "c", ImageName: "alpine", State: "running", CreateTime: "2026-01-03"},
		{Name: "b", ImageName: "sha256:123", SourceImage: "docker.io/nginx", State: "exited", CreateTime: "2026-01-01"},
		{Name: "a", ImageName: "redis", State: "running", CreateTime: "2026-01-02"},
		{Name: "z", ImageName: "zoo", State: "paused", IsPinned: true},
	}
	for _, tt := range []struct{ key, order, want string }{
		{"name", constant.OrderAsc, "zabc"},
		{"name", constant.OrderDesc, "zcba"},
		{"createdAt", constant.OrderDesc, "zcab"},
		{"imageName", constant.OrderAsc, "zcba"},
		{"imageName", constant.OrderDesc, "zabc"},
		{"state", constant.OrderAsc, "zbac"},
		{"state", constant.OrderDesc, "zacb"},
	} {
		rows := slices.Clone(records)
		sortContainerRecords(rows, dto.PageContainer{OrderBy: tt.key, Order: tt.order})
		got := ""
		for _, row := range rows {
			got += row.Name
		}
		if got != tt.want {
			t.Errorf("%s %s: got %s, want %s", tt.key, tt.order, got, tt.want)
		}
	}
}

func TestNetworkAndVolumeSort(t *testing.T) {
	for _, tt := range []struct{ key, order, networkOrder, volumeOrder string }{
		{"", "", "cab", "bac"},
		{"name", constant.OrderAsc, "abc", "abc"},
		{"name", constant.OrderDesc, "cba", "cba"},
		{"driver", constant.OrderAsc, "bac", "bac"},
		{"driver", constant.OrderDesc, "acb", "acb"},
		{"createdAt", constant.OrderAsc, "cab", "cab"},
		{"createdAt", constant.OrderDesc, "bac", "bac"},
	} {
		networks := []network.Inspect{
			{Name: "c", Driver: "local", Created: time.Unix(1, 0)},
			{Name: "b", Driver: "bridge", Created: time.Unix(3, 0)},
			{Name: "a", Driver: "local", Created: time.Unix(2, 0)},
		}
		var volumes []*volume.Volume
		for _, n := range networks {
			volumes = append(volumes, &volume.Volume{Name: n.Name, Driver: n.Driver, CreatedAt: n.Created.UTC().Format(time.RFC3339)})
		}
		req := dto.PageContainerResource{OrderBy: tt.key, Order: tt.order}
		sortNetworks(networks, req)
		sortVolumes(volumes, req)
		n, v := "", ""
		for i := range networks {
			n += networks[i].Name
			v += volumes[i].Name
		}
		if n != tt.networkOrder || v != tt.volumeOrder {
			t.Errorf("%s %s: got %s/%s, want %s/%s", tt.key, tt.order, n, v, tt.networkOrder, tt.volumeOrder)
		}
	}
}
