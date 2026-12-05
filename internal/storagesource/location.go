package storagesource

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"
)

// CatalogLocation is an internal identity, never a filename to open or a URL.
// Revisions deliberately do not participate in the catalog identity.
func CatalogLocation(locationID uuid.UUID, entryID string) (string, error) {
	digest, err := catalogLocationDigest(locationID, entryID)
	if err != nil {
		return "", err
	}
	return "bloem-storage:" + digest, nil
}

// LocationCatalogPrefix is the path-scope prefix for a fallback-scoped native
// storage location ("bloem-storage:<locationID>"). Files under that location
// carry ScopedCatalogLocation paths ("bloem-storage:<locationID>/<sha256>"),
// so pathscope.DescendantRange matches every file of the location without
// touching non-fallback native catalog rows.
func LocationCatalogPrefix(locationID uuid.UUID) string {
	if locationID == uuid.Nil {
		return ""
	}
	return "bloem-storage:" + locationID.String()
}

// ScopedCatalogLocation is the location-prefixed catalog identity used by
// fallback-scoped native storage locations.
func ScopedCatalogLocation(locationID uuid.UUID, entryID string) (string, error) {
	digest, err := catalogLocationDigest(locationID, entryID)
	if err != nil {
		return "", err
	}
	return LocationCatalogPrefix(locationID) + "/" + digest, nil
}

// LocationCatalogPath returns the catalog identity for entryID under location:
// ScopedCatalogLocation when location is fallback-scoped, else CatalogLocation.
func LocationCatalogPath(location Location, entryID string) (string, error) {
	if location.FallbackScoped {
		return ScopedCatalogLocation(location.ID, entryID)
	}
	return CatalogLocation(location.ID, entryID)
}

// MatchesCatalogLocation reports whether filePath is the valid catalog
// identity (unscoped or fallback-scoped) for (locationID, entryID).
func MatchesCatalogLocation(locationID uuid.UUID, entryID, filePath string) bool {
	digest, err := catalogLocationDigest(locationID, entryID)
	if err != nil {
		return false
	}
	return filePath == "bloem-storage:"+digest || filePath == LocationCatalogPrefix(locationID)+"/"+digest
}

func catalogLocationDigest(locationID uuid.UUID, entryID string) (string, error) {
	if locationID == uuid.Nil || !validText(entryID, 1024, true) {
		return "", fmt.Errorf("invalid storage catalog identity")
	}
	data := make([]byte, 20+len(entryID))
	copy(data, locationID[:])
	binary.BigEndian.PutUint32(data[16:20], uint32(len(entryID)))
	copy(data[20:], entryID)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}
