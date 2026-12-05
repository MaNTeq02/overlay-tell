package main

import (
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
	wmRosterAPIProgress = wmUpdateProgress + 1
	rosterAPILabel      = "فهرست مستقیم تلگرام (بدون خواندن تصویر)"
	rosterVerifying     = 101
	rosterWaiting       = 102
)

//go:embed roster_api_packages.json
var rosterAPIPackages []byte

var (
	rosterAPIButton uintptr
	rosterAPIChosen uintptr
	rosterAPIResult = make(chan rosterAPIEvent, 2)
)

type rosterAPIEvent struct {
	err      error
	finished bool
	bridge   *voiceBridge
}

func openRosterAPI(hybrid bool) {
	rosterAPIChosen = rosterAPIButton
	if hybrid {
		rosterAPIChosen = hybridButton
	}
	user32.NewProc("EnableWindow").Call(rosterAPIButton, 0)
	user32.NewProc("EnableWindow").Call(hybridButton, 0)
	setText(rosterAPIChosen, "در حال بررسی فایل فهرست…")
	hwnd := mainWindow
	go func() {
		post := func(event rosterAPIEvent) {
			rosterAPIResult <- event
			postFrame.Call(hwnd, wmRosterAPILaunched, 0, 0)
		}
		progress := func(step uintptr) { postFrame.Call(hwnd, wmRosterAPIProgress, step, 0) }
		path, err := prepareRosterAPI(progress)
		if err != nil {
			post(rosterAPIEvent{err: fmt.Errorf("آماده‌سازی فایل فهرست: %w", err)})
			return
		}
		progress(rosterWaiting)
		bridge, exited, err := startRosterAPI(path, hybrid, hwnd)
		if err != nil {
			post(rosterAPIEvent{err: err})
			return
		}
		post(rosterAPIEvent{bridge: bridge})
		err = <-exited
		if bridge != nil {
			bridge.cancel()
		}
		post(rosterAPIEvent{finished: true, err: err, bridge: bridge})
	}()
}

func prepareRosterAPI(progress func(uintptr)) (string, error) {
	var index struct {
		Revision string                  `json:"revision"`
		Assets   map[string]releaseAsset `json:"assets"`
	}
	if err := json.Unmarshal(rosterAPIPackages, &index); err != nil {
		return "", err
	}
	asset, ok := index.Assets[runtime.GOARCH]
	if !ok {
		return "", errors.New("direct roster unavailable for this Windows architecture")
	}
	asset.URL = "https://raw.githubusercontent.com/" + releaseRepo + "/" + index.Revision + "/downloads/" + asset.Name
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	cache := filepath.Join(root, "TelegramSpeakerOverlay", "tools", index.Revision)
	if path := localRosterPackage(asset, filepath.Dir(exe), cache); path != "" {
		return path, nil
	}
	if err = os.MkdirAll(cache, 0700); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(cache, "download-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	payload := filepath.Join(stage, asset.Name)
	previous := uintptr(101)
	onDownload := func(received int64) {
		percent := uintptr(min(100, 100*received/asset.Size))
		if percent != previous {
			previous = percent
			progress(percent)
		}
	}
	onDownload(0)
	if err = asset.downloadProgress(http.DefaultClient, payload, onDownload, 25*time.Second); err != nil {
		return "", err
	}
	progress(rosterVerifying)
	path := filepath.Join(cache, asset.Name)
	if err = os.Rename(payload, path); err != nil {
		return "", err
	}
	return path, nil
}

func startRosterAPI(path string, hybrid bool, hwnd uintptr) (*voiceBridge, <-chan error, error) {
	var requestSelect func()
	if hybrid {
		requestSelect = func() { postFrame.Call(hwnd, wmHybridSelect, 0, 0) }
	}
	bridge, err := startVoiceBridge(requestSelect)
	if err != nil {
		return nil, nil, err
	}
	portArg, tokenArg := "--ready-port", "--ready-token"
	if hybrid {
		portArg, tokenArg = "--visual-port", "--visual-token"
	}
	cmd := exec.Command(path, portArg, bridge.port, tokenArg, bridge.token)
	if err = cmd.Start(); err != nil {
		bridge.cancel()
		return nil, nil, err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	timer := time.NewTimer(45 * time.Second)
	defer timer.Stop()
	select {
	case <-bridge.ready:
		if !hybrid {
			bridge.cancel()
			return nil, exited, nil
		}
		return bridge, exited, nil
	case err := <-exited:
		bridge.cancel()
		if err != nil {
			return nil, nil, fmt.Errorf("پنجرهٔ ورود باز نشد (%w)", err)
		}
		return nil, nil, errors.New("برنامهٔ فهرست پیش از باز شدن پنجرهٔ ورود بسته شد.")
	case <-timer.C:
		bridge.cancel()
		cmd.Process.Kill()
		return nil, nil, errors.New("پنجرهٔ ورود پس از ۴۵ ثانیه آماده نشد. دوباره روی دکمه بزن.")
	}
}
