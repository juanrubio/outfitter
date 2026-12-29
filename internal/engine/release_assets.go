package engine

import "fmt"

// Platform is an operating system and architecture as Go names them.
type Platform struct{ GOOS, GOARCH string }

// ReleasePlatforms are the platforms every release has a binary for.
var ReleasePlatforms = []Platform{
	{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"},
}

// ReleaseChecksumsName is the checksum file attached to every release.
const ReleaseChecksumsName = "SHA256SUMS"

// ReleaseAssetName returns the file name of the release binary for a platform.
// Installed copies look for exactly this name when they update themselves, so
// changing it stops them from updating.
func ReleaseAssetName(version, goos, goarch string) string {
	return fmt.Sprintf("outfitter_%s_%s_%s", version, goos, goarch)
}
