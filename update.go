package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const releaseRepo = "MaNTeq02/overlay-tell"
const appVersion = "1.4.9"
const updateLimit = 32 << 20

type releaseAsset struct {
	Name   string `json:"name"`
	URL    string `json:"-"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

func releaseVersion(tag string) ([3]uint64, error) {
	var v [3]uint64
	parts := strings.Split(strings.TrimPrefix(tag, "v"), ".")
	if len(parts) != len(v) {
		return v, errors.New("invalid release version")
	}
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 32)
		if err != nil || strconv.FormatUint(n, 10) != part {
			return v, errors.New("invalid release version")
		}
		v[i] = n
	}
	return v, nil
}

func latestUpdate(client *http.Client, installed, filename string) (releaseAsset, error) {
	const base = "https://raw.githubusercontent.com/" + releaseRepo + "/"
	// The mutable manifest can stay cached on GitHub's CDN. The binaries
	// below still use immutable commit URLs and retain normal caching.
	url := base + "main/downloads/update.json?check=" + strconv.FormatInt(time.Now().UnixNano(), 10)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return releaseAsset{}, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		return releaseAsset{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return releaseAsset{}, fmt.Errorf("GitHub manifest HTTP %d", resp.StatusCode)
	}
	var release struct {
		Tag      string         `json:"version"`
		Revision string         `json:"revision"`
		Assets   []releaseAsset `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return releaseAsset{}, err
	}
	next, err := releaseVersion(release.Tag)
	if err != nil {
		return releaseAsset{}, err
	}
	current, err := releaseVersion(installed)
	if err != nil {
		return releaseAsset{}, err
	}
	for i := range next {
		if next[i] < current[i] {
			return releaseAsset{}, fmt.Errorf("گیت‌هاب فهرست نسخهٔ قدیمی‌تر (%s) را برگرداند. دوباره تلاش کن.", release.Tag)
		}
		if next[i] > current[i] {
			break
		}
	}
	if next == current {
		return releaseAsset{}, nil
	}
	if _, err := hex.DecodeString(release.Revision); err != nil || len(release.Revision) != 40 {
		return releaseAsset{}, errors.New("invalid GitHub commit in update manifest")
	}
	for _, asset := range release.Assets {
		if asset.Name == filename {
			asset.URL = base + release.Revision + "/downloads/" + filename
			if _, err := asset.hash(); err != nil {
				return releaseAsset{}, err
			}
			if asset.Size <= 0 || asset.Size > updateLimit {
				return releaseAsset{}, errors.New("invalid release asset size")
			}
			return asset, nil
		}
	}
	return releaseAsset{}, errors.New("Windows executable missing from update manifest")
}

func (a releaseAsset) hash() ([]byte, error) {
	digest, ok := strings.CutPrefix(a.Digest, "sha256:")
	if !ok || len(digest) != 64 {
		return nil, errors.New("missing SHA-256 digest")
	}
	return hex.DecodeString(digest)
}

func (a releaseAsset) download(client *http.Client, path string) error {
	return a.downloadProgress(client, path, nil, 60*time.Second)
}

func (a releaseAsset) downloadProgress(client *http.Client, path string, progress func(int64), idle time.Duration) (err error) {
	const attempts = 5
	digest, err := a.hash()
	if err != nil {
		return err
	}
	if a.Size <= 0 || a.Size > updateLimit {
		return errors.New("invalid download size")
	}
	// A healthy slow transfer can take longer than the time allowed for
	// the small update manifest. The idle watchdog limits stalled reads.
	transfer := *client
	transfer.Timeout = 0
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(path)
		}
	}()

	var offset int64
	var failure error
	for attempt := 0; attempt < attempts; attempt++ {
		var retry bool
		offset, retry, failure = a.downloadPart(&transfer, file, offset, progress, idle)
		if failure == nil || !retry {
			break
		}
		if attempt+1 < attempts {
			time.Sleep(250 * time.Millisecond << attempt)
		}
	}
	if failure != nil {
		return fmt.Errorf("update download: %w", failure)
	}
	if offset != a.Size {
		return errors.New("download failed size verification")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	if !bytes.Equal(hash.Sum(nil), digest) {
		return errors.New("download failed SHA-256 verification")
	}
	return nil
}

func (a releaseAsset) downloadPart(client *http.Client, file *os.File, offset int64, progress func(int64), idle time.Duration) (int64, bool, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watchdog := time.AfterFunc(idle, cancel)
	defer watchdog.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return offset, false, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("no download progress for %s: %w", idle, err)
		}
		return offset, true, err
	}
	defer resp.Body.Close()
	watchdog.Reset(idle)

	switch resp.StatusCode {
	case http.StatusOK:
		if offset > 0 {
			// Some intermediaries ignore Range and send the whole file.
			if err = file.Truncate(0); err != nil {
				return offset, false, err
			}
			offset = 0
			if progress != nil {
				progress(0)
			}
		}
	case http.StatusPartialContent:
		expected := fmt.Sprintf("bytes %d-%d/%d", offset, a.Size-1, a.Size)
		if resp.Header.Get("Content-Range") != expected {
			return offset, false, errors.New("GitHub returned an unexpected byte range")
		}
	default:
		status := resp.StatusCode
		retry := status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500
		return offset, retry, fmt.Errorf("GitHub download HTTP %d", status)
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return offset, false, err
	}
	reader := &downloadReader{body: resp.Body, watchdog: watchdog, idle: idle, offset: offset, progress: progress}
	n, err := io.Copy(file, io.LimitReader(reader, a.Size-offset+1))
	offset += n
	var fileErr *os.PathError
	switch {
	case offset > a.Size:
		return offset, false, errors.New("download exceeded expected size")
	case errors.As(err, &fileErr):
		return offset, false, err
	case offset == a.Size:
		return offset, false, nil // Size and SHA-256 are checked before use.
	case ctx.Err() != nil:
		return offset, true, fmt.Errorf("no download progress for %s: %w", idle, ctx.Err())
	case err != nil:
		return offset, true, err
	default:
		return offset, true, io.ErrUnexpectedEOF
	}
}

type downloadReader struct {
	body     io.Reader
	watchdog *time.Timer
	idle     time.Duration
	offset   int64
	progress func(int64)
}

func (r *downloadReader) Read(p []byte) (int, error) {
	n, err := r.body.Read(p)
	if n > 0 {
		r.watchdog.Reset(r.idle)
		r.offset += int64(n)
		if r.progress != nil {
			r.progress(r.offset)
		}
	}
	return n, err
}
