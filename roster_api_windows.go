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
	bridge   *voiceBridge
}

func openRosterAPI(hybrid bool) {
	user32.NewProc("EnableWindow").Call(rosterAPIButton, 0)
	user32.NewProc("EnableWindow").Call(hybridButton, 0)
	setText(rosterAPIButton, "در حال آماده‌سازی فهرست مستقیم…")
	hwnd := mainWindow
	go func() {
		post := func(event rosterAPIEvent) {
			rosterAPIResult <- event
			postFrame.Call(hwnd, wmRosterAPILaunched, 0, 0)
		}
		cmd, bridge, err := launchRosterAPI(hybrid)
		post(rosterAPIEvent{err: err, bridge: bridge})
		if err == nil {
			err = cmd.Wait()
			if bridge != nil {
				bridge.cancel()
			}
			post(rosterAPIEvent{finished: true, err: err, bridge: bridge})
		}
	}()
}

func launchRosterAPI(hybrid bool) (*exec.Cmd, *voiceBridge, error) {
	var index struct {
		Revision string                  `json:"revision"`
		Assets   map[string]releaseAsset `json:"assets"`
	}
	if err := json.Unmarshal(rosterAPIPackages, &index); err != nil {
		return nil, nil, err
	}
	asset, ok := index.Assets[runtime.GOARCH]
	if !ok {
		return nil, nil, errors.New("direct roster unavailable for this Windows architecture")
	}
	// The revision and SHA-256 come from the application build, not from
	// response headers or a mutable executable URL.
	asset.URL = "https://raw.githubusercontent.com/" + releaseRepo + "/" + index.Revision + "/downloads/" + asset.Name
	root, err := os.UserConfigDir()
	if err != nil {
		return nil, nil, err
	}
	dir := filepath.Join(root, "TelegramSpeakerOverlay", "tools", index.Revision)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, nil, err
	}
	path := filepath.Join(dir, asset.Name)
	if data, err := os.ReadFile(path); err != nil || int64(len(data)) != asset.Size || fmt.Sprintf("sha256:%x", sha256.Sum256(data)) != asset.Digest {
		stage, err := os.MkdirTemp(dir, "download-")
		if err != nil {
			return nil, nil, err
		}
		defer os.RemoveAll(stage)
		payload := filepath.Join(stage, asset.Name)
		if err = asset.download(&http.Client{Timeout: 90 * time.Second}, payload); err != nil {
			return nil, nil, err
		}
		if err = os.Rename(payload, path); err != nil {
			return nil, nil, err
		}
	}
	var bridge *voiceBridge
	var args []string
	if hybrid {
		bridge, err = startVoiceBridge()
		if err != nil {
			return nil, nil, err
		}
		args = []string{"--visual-port", bridge.port, "--visual-token", bridge.token}
	}
	cmd := exec.Command(path, args...)
	if err = cmd.Start(); err != nil {
		if bridge != nil {
			bridge.cancel()
		}
		return nil, nil, err
	}
	return cmd, bridge, nil
}
