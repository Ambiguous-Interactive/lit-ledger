package api

import (
	"net/http"
	"runtime/debug"

	"github.com/labstack/echo/v5"
)

// The versioning policy for these values is in docs/openapi.yaml
// info.description.
const (
	serverInfoName            = "lit-ledger"
	serverAPIVersion          = 1
	serverMinClientAPIVersion = 1
	develBuildVersion         = "dev"
)

// Feature identifiers are API contract: adding one keeps apiVersion, and
// removing or renaming one is a breaking change.
const (
	serverFeatureKOReaderSync = "koreaderSync"
	serverFeatureOPDS         = "opds"
	serverFeatureUploads      = "uploads"
)

type serverInfoAuthPayload struct {
	OIDC           bool `json:"oidc"`
	NativeRedirect bool `json:"nativeRedirect"`
	Invitations    bool `json:"invitations"`
}

type serverInfoPayload struct {
	Name                string                `json:"name"`
	Version             string                `json:"version"`
	APIVersion          int                   `json:"apiVersion"`
	MinClientAPIVersion int                   `json:"minClientApiVersion"`
	Features            []string              `json:"features"`
	Auth                serverInfoAuthPayload `json:"auth"`
}

// serverInfoHandler serves the discovery document that clients read before
// sign-in. It carries only capability flags, never hosts, paths or config.
type serverInfoHandler struct {
	payload serverInfoPayload
}

func newServerInfoHandler(version string, auth serverInfoAuthPayload, uploads bool) serverInfoHandler {
	features := []string{serverFeatureKOReaderSync, serverFeatureOPDS}
	if uploads {
		features = append(features, serverFeatureUploads)
	}
	return serverInfoHandler{payload: serverInfoPayload{
		Name:                serverInfoName,
		Version:             version,
		APIVersion:          serverAPIVersion,
		MinClientAPIVersion: serverMinClientAPIVersion,
		Features:            features,
		Auth:                auth,
	}}
}

// ServerInfo reports the server's identity, API version range and
// capabilities to any caller.
func (h serverInfoHandler) ServerInfo(c *echo.Context) error {
	return c.JSON(http.StatusOK, ItemResponse[serverInfoPayload]{Data: h.payload})
}

func serverBuildVersion() string {
	return buildVersion(stampedVersion, debug.ReadBuildInfo)
}

// stampedVersion is set via go build -ldflags -X at image build time so a
// Docker image (.dockerignore drops .git) reports the release tag instead of
// the module version's "dev".
var stampedVersion string

// buildVersion returns the release version stamped in via -ldflags -X, or the
// main module version Go stamps from the VCS tag or commit, or "dev" when the
// build carried neither.
func buildVersion(stamped string, readBuildInfo func() (*debug.BuildInfo, bool)) string {
	if stamped != "" {
		return stamped
	}
	info, ok := readBuildInfo()
	if !ok || info == nil {
		return develBuildVersion
	}
	switch info.Main.Version {
	case "", "(devel)":
		return develBuildVersion
	default:
		return info.Main.Version
	}
}
