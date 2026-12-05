package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalRosterPackageRequiresPinnedDigest(t *testing.T) {
	const executable = "TelegramRosterAPI.exe"
	data := []byte("trusted helper fixture")
	bundle, cache := t.TempDir(), t.TempDir()
	asset := releaseAsset{Name: executable, Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}
	corrupt := append([]byte(nil), data...)
	corrupt[0] ^= 1
	bundleExe, cacheExe := filepath.Join(bundle, executable), filepath.Join(cache, executable)
	if err := os.WriteFile(bundleExe, corrupt, 0700); err != nil {
		t.Fatal(err)
	}
	if path := localRosterPackage(asset, bundle, cache); path != "" {
		t.Fatalf("accepted modified local package %q", path)
	}
	if err := os.WriteFile(cacheExe, data, 0700); err != nil {
		t.Fatal(err)
	}
	if path := localRosterPackage(asset, bundle, cache); path != cacheExe {
		t.Fatalf("did not use verified cached package: %q", path)
	}
	if err := os.WriteFile(bundleExe, data, 0700); err != nil {
		t.Fatal(err)
	}
	if path := localRosterPackage(asset, bundle, cache); path != bundleExe {
		t.Fatalf("did not use the verified package beside the app: %q", path)
	}
}
