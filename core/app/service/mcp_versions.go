package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/core/app/dto"
	contract "github.com/1Panel-dev/1Panel/core/utils/mcp"
	"github.com/1Panel-dev/1Panel/core/utils/mcpruntime"
	"github.com/1Panel-dev/1Panel/core/utils/req_helper/proxy_local"
	"github.com/distribution/reference"
)

const mcpVersionCatalogPath = "/internal/mcp/versions"

type mcpVersionRelease struct {
	Version string `json:"version"`
	Image   string `json:"image"`
}

func (r mcpVersionRelease) id() string {
	digest := sha256.Sum256([]byte(r.Version + "\x00" + r.Image))
	return hex.EncodeToString(digest[:])
}

type mcpVersionCatalog struct {
	Versions []mcpVersionRelease `json:"versions"`
	Reason   string              `json:"reason,omitempty"`
}

func readMCPVersionCatalog(ctx context.Context, version string) (mcpVersionCatalog, error) {
	var result mcpVersionCatalog
	data, err := json.Marshal(struct {
		Version string `json:"version,omitempty"`
	}{Version: version})
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	client := proxy_local.NewReusableClient()
	defer client.CloseIdleConnections()
	response, err := client.OpenWithContext(ctx, mcpVersionCatalogPath, http.MethodPost, bytes.NewReader(data), nil)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	const limit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || response.StatusCode != http.StatusOK || len(body) > limit ||
		contract.DecodeObjectLimit(body, &result, limit) != nil || result.Versions == nil {
		return mcpVersionCatalog{}, errors.New("invalid MCP version catalog response from the local Agent")
	}
	return result, nil
}

func (s *MCPRuntimeService) loadVersions(ctx context.Context, version string) (mcpVersionCatalog, error) {
	read := s.readVersionCatalog
	if read == nil {
		read = readMCPVersionCatalog
	}
	result, err := read(ctx, version)
	if err != nil {
		return mcpVersionCatalog{}, mcpVersionCatalogUnavailable()
	}
	switch result.Reason {
	case "":
	case "catalog_unavailable", "no_compatible_versions", "version_unavailable":
		if len(result.Versions) == 0 {
			return result, nil
		}
		return mcpVersionCatalog{}, mcpVersionCatalogUnavailable()
	default:
		return mcpVersionCatalog{}, mcpVersionCatalogUnavailable()
	}
	for _, release := range result.Versions {
		if !isMCPStableVersion(release.Version) || !isMCPOfficialImage(release.Image) {
			return mcpVersionCatalog{}, mcpVersionCatalogUnavailable()
		}
	}
	return result, nil
}

func (s *MCPRuntimeService) Versions(ctx context.Context) (dto.MCPRuntimeVersions, error) {
	catalog, err := s.loadVersions(ctx, "")
	if err != nil {
		return dto.MCPRuntimeVersions{}, err
	}
	result := dto.MCPRuntimeVersions{Versions: make([]dto.MCPRuntimeVersion, 0, len(catalog.Versions)), Reason: catalog.Reason}
	for _, release := range catalog.Versions {
		result.Versions = append(result.Versions, dto.MCPRuntimeVersion{Version: release.Version, ReleaseID: release.id()})
	}
	return result, nil
}

func (s *MCPRuntimeService) resolveVersion(ctx context.Context, version, releaseID string) (mcpVersionRelease, error) {
	if !isMCPStableVersion(version) || len(releaseID) != sha256.Size*2 {
		return mcpVersionRelease{}, contract.Invalid()
	}
	catalog, err := s.loadVersions(ctx, version)
	if err != nil {
		return mcpVersionRelease{}, err
	}
	if len(catalog.Versions) != 1 || catalog.Versions[0].Version != version || catalog.Versions[0].id() != releaseID {
		return mcpVersionRelease{}, mcpVersionUnavailable()
	}
	return catalog.Versions[0], nil
}

func mcpVersionUnavailable() error {
	return contract.Conflict("mcp_version_unavailable", "The selected MCP app version is unavailable; refresh the version list")
}

func mcpVersionCatalogUnavailable() error {
	return contract.Fail("MCP_APP_VERSIONS_UNAVAILABLE", http.StatusServiceUnavailable, "The MCP app version catalog could not be loaded")
}

func isMCPStableVersion(version string) bool {
	version = strings.TrimPrefix(version, "v")
	if len(version) > 63 || strings.Count(version, ".") != 2 {
		return false
	}
	// Require canonical decimal components that the common comparator can parse.
	for part := range strings.SplitSeq(version, ".") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || strconv.Itoa(n) != part {
			return false
		}
	}
	return true
}

func isMCPOfficialImage(image string) bool {
	if mcpruntime.ValidateDockerImage(image) != nil {
		return false
	}
	name, err := reference.ParseNormalizedNamed(image)
	if err != nil || reference.TrimNamed(name).Name() != "docker.io/"+mcpruntime.DockerImageRepository {
		return false
	}
	if _, ok := name.(reference.Digested); ok {
		return true
	}
	tag, ok := name.(reference.Tagged)
	return ok && isMCPStableVersion(tag.Tag())
}
