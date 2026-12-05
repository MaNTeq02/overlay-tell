package main

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
)

// An extracted full package can start without the GitHub request. The
// bundled file and the cache are both subject to the same pinned digest.
func localRosterPackage(asset releaseAsset, directories ...string) string {
	expected, err := asset.hash()
	if err != nil || asset.Size <= 0 || asset.Size > updateLimit {
		return ""
	}
	for _, directory := range directories {
		path := filepath.Join(directory, asset.Name)
		if checkRosterPackage(path, asset.Size, expected) {
			return path
		}
	}
	return ""
}

func checkRosterPackage(path string, size int64, expected []byte) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(file, size+1))
	return err == nil && n == size && bytes.Equal(digest.Sum(nil), expected)
}
