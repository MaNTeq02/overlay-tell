package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifiedUpdateDownload(t *testing.T) {
	data := "replacement executable fixture"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, data)
	}))
	defer server.Close()
	asset := releaseAsset{URL: server.URL, Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data)))}
	path := filepath.Join(t.TempDir(), "payload.exe")
	if err := asset.download(server.Client(), path); err != nil {
		t.Fatal(err)
	}
	asset.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("wrong")))
	bad := filepath.Join(t.TempDir(), "payload.exe")
	if err := asset.download(server.Client(), bad); err == nil {
		t.Fatal("accepted a mismatched digest")
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("invalid download left a payload behind")
	}
}
