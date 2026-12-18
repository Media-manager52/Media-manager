package plexaccess

import (
	"net"
	"strings"

	"github.com/media-manager/media-manager/internal/adapters/cosmos"
)

// findPlex picks Plex's container: the one the Plex connection's address
// names (container name, network alias or address), else the only container
// whose image is Plex. With several, it returns them to choose from.
func findPlex(containers []cosmos.ContainerSummary, selfID, host, chosen string) (string, []string) {
	host = strings.ToLower(strings.TrimSpace(host))
	if ip := plexDirectAddress(host); ip != "" {
		host = ip
	}
	return cosmos.FindContainer(containers, selfID, host, chosen, func(image string) bool {
		return strings.Contains(image, "plex") && !strings.Contains(image, "meta-manager") && !strings.Contains(image, "kometa")
	})
}

// plexDirectAddress reads the address out of a plex.direct name such as
// "172-18-0-6.<hash>.plex.direct".
func plexDirectAddress(host string) string {
	if !strings.HasSuffix(host, ".plex.direct") {
		return ""
	}
	first, _, _ := strings.Cut(host, ".")
	ip := net.ParseIP(strings.ReplaceAll(first, "-", "."))
	if ip == nil {
		return ""
	}
	return ip.String()
}
