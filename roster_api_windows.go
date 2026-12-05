package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

const (
	rosterAPIID         = 128
	wmRosterAPILaunched = wmUpdateReady + 1
	rosterAPILabel      = "فهرست مستقیم تلگرام (بدون خواندن تصویر)"
)

//go:embed roster_api_packages.json
var rosterAPIPackages []byte

var (
	rosterAPIButton uintptr
	rosterAPIResult = make(chan rosterAPIEvent, 2)
)

type rosterAPIEvent struct {
	err      error
	finished bool
}

func openRosterAPI() {
	user32.NewProc("EnableWindow").Call(rosterAPIButton, 0)
	setText(rosterAPIButton, "در حال آماده‌سازی فهرست مستقیم…")
	hwnd := mainWindow
	go func() {
		post := func(event rosterAPIEvent) {
			rosterAPIResult <- event
			postFrame.Call(hwnd, wmRosterAPILaunched, 0, 0)
		}
		cmd, err := launchRosterAPI()
		post(rosterAPIEvent{err: err})
		if err == nil {
			post(rosterAPIEvent{finished: true, err: cmd.Wait()})
		}
	}()
}

func launchRosterAPI() (*exec.Cmd, error) {
	var index struct {
		Revision string                  `json:"revision"`
		Assets   map[string]releaseAsset `json:"assets"`
	}
	if err := json.Unmarshal(rosterAPIPackages, &index); err != nil {
		return nil, err
	}
	asset, ok := index.Assets[runtime.GOARCH]
	if !ok {
		return nil, errors.New("direct roster unavailable for this Windows architecture")
	}
	// The revision and SHA-256 come from the application build, not from
	// response headers or a mutable executable URL.
	asset.URL = "https://raw.githubusercontent.com/" + releaseRepo + "/" + index.Revision + "/downloads/" + asset.Name
	root, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, "TelegramSpeakerOverlay", "tools", index.Revision)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, asset.Name)
	if data, err := os.ReadFile(path); err != nil || int64(len(data)) != asset.Size || fmt.Sprintf("sha256:%x", sha256.Sum256(data)) != asset.Digest {
		stage, err := os.MkdirTemp(dir, "download-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(stage)
		payload := filepath.Join(stage, asset.Name)
		if err = asset.download(&http.Client{Timeout: 90 * time.Second}, payload); err != nil {
			return nil, err
		}
		if err = os.Rename(payload, path); err != nil {
			return nil, err
		}
	}
	cmd := exec.Command(path)
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}
