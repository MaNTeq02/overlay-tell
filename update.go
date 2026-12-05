package main

import (
	"bytes"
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
)

const releaseRepo = "MaNTeq02/overlay-tell"
const appVersion = "1.1.1"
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
	resp, err := client.Get(base + "main/downloads/update.json")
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
	newer := false
	for i := range next {
		if next[i] != current[i] {
			newer = next[i] > current[i]
			break
		}
	}
	if !newer {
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

func (a releaseAsset) download(client *http.Client, path string) (err error) {
	digest, err := a.hash()
	if err != nil {
		return err
	}
	resp, err := client.Get(a.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub download HTTP %d", resp.StatusCode)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(path)
		}
	}()
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(resp.Body, a.Size+1))
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n != a.Size || !bytes.Equal(hash.Sum(nil), digest) {
		return errors.New("download failed SHA-256 or size verification")
	}
	return nil
}
