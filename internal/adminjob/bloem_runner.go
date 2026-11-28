package adminjob

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"

	"github.com/Silo-Server/silo-server/internal/catalogseed"
)

func verifyCatalogSeedDigest(data []byte, expected string) error {
	if expected == "" {
		return nil
	}
	want, err := hex.DecodeString(expected)
	if err != nil || len(want) != sha256.Size {
		return fmt.Errorf("catalog import source digest is invalid")
	}
	actual := sha256.Sum256(data)
	if subtle.ConstantTimeCompare(actual[:], want) != 1 {
		return fmt.Errorf("catalog import source digest mismatch")
	}
	return nil
}

// bloemVerifyCatalogSeedSource checks a staged source against the digest its
// staged object key names (BloemStagedCatalogSeedKey), which the handler
// computed when it staged the download. A key without one, such as an
// uploaded source, is not checked. Silo's import streams its source, so a
// staged source is read once, at most the bounded compressed size, checked,
// and handed on as the checked bytes; *data still closes the original source.
func bloemVerifyCatalogSeedSource(data *io.ReadCloser, sourceKey string) error {
	expected := bloemStagedCatalogSeedDigest(sourceKey)
	if expected == "" {
		return nil
	}
	source := *data
	checked, err := io.ReadAll(io.LimitReader(source, catalogseed.MaxCompressedBundleBytes+1))
	if err != nil {
		return fmt.Errorf("reading catalog import source: %w", err)
	}
	if err := verifyCatalogSeedDigest(checked, expected); err != nil {
		return err
	}
	*data = struct {
		io.Reader
		io.Closer
	}{bytes.NewReader(checked), source}
	return nil
}

// bloemStagedCatalogSeedKeyPattern matches BloemStagedCatalogSeedKey's keys.
var bloemStagedCatalogSeedKeyPattern = regexp.MustCompile(`^catalog-seeds/imports/[0-9a-f]{32}/([0-9a-f]{64})\.json\.gz$`)

// BloemStagedCatalogSeedKey is the object key a remote catalog seed is staged
// under: a random nonce, then the SHA-256 of the staged bytes. The import job
// checks the object it reads against that digest, so the job request needs
// no field of its own for it.
func BloemStagedCatalogSeedKey(nonce [16]byte, digestHex string) string {
	return fmt.Sprintf("catalog-seeds/imports/%x/%s.json.gz", nonce, digestHex)
}

// bloemStagedCatalogSeedDigest returns the digest a staged key names, or ""
// for any other key.
func bloemStagedCatalogSeedDigest(key string) string {
	if m := bloemStagedCatalogSeedKeyPattern.FindStringSubmatch(key); m != nil {
		return m[1]
	}
	return ""
}
