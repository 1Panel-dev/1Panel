package response

type MCPAppVersion struct {
	Version string `json:"version"`
	Image   string `json:"image"`
}

type MCPAppVersions struct {
	Versions []MCPAppVersion `json:"versions"`
	Reason   string          `json:"reason,omitempty"`
}
