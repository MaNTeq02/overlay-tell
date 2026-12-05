package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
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

func TestUpdateResumesAfterStall(t *testing.T) {
	data := "first chunk and remaining executable data"
	const offset = 11
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			fmt.Fprint(w, data[:offset])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		if got := r.Header.Get("Range"); got != fmt.Sprintf("bytes=%d-", offset) {
			t.Errorf("resumed with %q", got)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, len(data)-1, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		fmt.Fprint(w, data[offset:])
	}))
	defer server.Close()
	asset := releaseAsset{URL: server.URL, Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data)))}
	path := filepath.Join(t.TempDir(), "update.exe")
	var last int64
	if err := asset.downloadProgress(server.Client(), path, func(n int64) {
		if n < last {
			t.Errorf("progress moved backwards: %d -> %d", last, n)
		}
		last = n
	}, 250*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 || last != asset.Size {
		t.Fatalf("requests=%d bytes=%d", requests.Load(), last)
	}
}

func TestSlowUpdateDoesNotUseManifestDeadline(t *testing.T) {
	data := "123456"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, c := range data {
			fmt.Fprint(w, string(c))
			w.(http.Flusher).Flush()
			time.Sleep(25 * time.Millisecond)
		}
	}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 20 * time.Millisecond
	asset := releaseAsset{URL: server.URL, Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data)))}
	if err := asset.downloadProgress(client, filepath.Join(t.TempDir(), "update.exe"), nil, 500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

func TestRestartWhenServerIgnoresRange(t *testing.T) {
	data := "download from the beginning"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			fmt.Fprint(w, data[:7])
			return
		}
		if r.Header.Get("Range") != "bytes=7-" {
			t.Errorf("expected request to resume, got %q", r.Header.Get("Range"))
		}
		fmt.Fprint(w, data)
	}))
	defer server.Close()
	asset := releaseAsset{URL: server.URL, Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data)))}
	if err := asset.download(server.Client(), filepath.Join(t.TempDir(), "update.exe")); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatalf("requests=%d", requests.Load())
	}
}
