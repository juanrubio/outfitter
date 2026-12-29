package engine

import "fmt"

// ReleaseChecksumsName is the checksum file attached to every release.
const ReleaseChecksumsName = "SHA256SUMS"

// ReleaseAssetName returns the file name of the release binary for a platform.
// Installed copies look for exactly this name when they update themselves, so
// changing it stops them from updating.
func ReleaseAssetName(version, goos, goarch string) string {
	return fmt.Sprintf("outfitter_%s_%s_%s", version, goos, goarch)
}
