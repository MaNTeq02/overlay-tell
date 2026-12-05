package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	updateID         = 125
	wmUpdateReady    = wmGameChanged + 1
	wmUpdateProgress = wmRosterAPILaunched + 1
	updatePrefix     = ".telegram-overlay-update-"
)

var (
	updateButton uintptr
	updateResult = make(chan updateStatus, 1)
)

type updateStatus struct {
	restart bool
	label   string
}

func startUpdate() {
	user32.NewProc("EnableWindow").Call(updateButton, 0)
	setText(updateButton, "در حال بررسی نسخه…")
	hwnd := mainWindow
	go func() {
		result, err := prepareUpdate(func(percent int64) {
			postFrame.Call(hwnd, wmUpdateProgress, uintptr(percent), 0)
		})
		if err != nil {
			result.label = "تلاش دوباره برای آپدیت"
		}
		updateResult <- result
		postFrame.Call(hwnd, wmUpdateReady, 0, 0)
		if err != nil {
			updateDialog(hwnd, "به‌روزرسانی انجام نشد.\n"+err.Error())
		}
	}()
}

func prepareUpdate(progress func(int64)) (updateStatus, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	filename := "TelegramCallOverlay.exe"
	if runtime.GOARCH == "arm64" {
		filename = "TelegramCallOverlay-arm64.exe"
	}
	asset, err := latestUpdate(client, appVersion, filename)
	if err != nil {
		return updateStatus{}, err
	}
	if asset.Name == "" {
		return updateStatus{label: "آخرین نسخه نصب است"}, nil
	}

	exe, err := os.Executable()
	if err != nil {
		return updateStatus{}, err
	}
	dir, err := os.MkdirTemp(filepath.Dir(exe), updatePrefix)
	if err != nil {
		return updateStatus{}, err
	}
	launched := false
	defer func() {
		if !launched {
			os.RemoveAll(dir)
		}
	}()
	payload := filepath.Join(dir, "new.exe")
	lastPercent := int64(-1)
	if err = asset.downloadProgress(client, payload, func(received int64) {
		percent := min(100, 100*received/asset.Size)
		if percent != lastPercent {
			lastPercent = percent
			progress(percent)
		}
	}, 60*time.Second); err != nil {
		return updateStatus{}, err
	}

	// The downloaded program runs in a separate process while the old
	// instance saves preferences and releases the installed executable.
	// Keep the verified replacement file separate from the running helper.
	helper := filepath.Join(dir, "helper.exe")
	data, err := os.ReadFile(payload)
	if err != nil {
		return updateStatus{}, err
	}
	if err = os.WriteFile(helper, data, 0700); err != nil {
		return updateStatus{}, err
	}
	cmd := exec.Command(helper, "--apply-update", exe, strconv.Itoa(os.Getpid()))
	if err = cmd.Start(); err != nil {
		return updateStatus{}, err
	}
	launched = true
	cmd.Process.Release()
	return updateStatus{restart: true}, nil
}

func updateDialog(hwnd uintptr, message string) {
	user32.NewProc("MessageBoxW").Call(hwnd, uintptr(unsafe.Pointer(utf16(message))), uintptr(unsafe.Pointer(utf16("Telegram Speaker Overlay"))), 0x30)
}

func updateArgs() bool {
	if len(os.Args) == 4 && os.Args[1] == "--apply-update" {
		if err := applyUpdate(os.Args[2], os.Args[3]); err != nil {
			updateDialog(0, "نصب نسخهٔ جدید ممکن نشد.\n"+err.Error())
		}
		return true
	}
	if len(os.Args) == 3 && os.Args[1] == "--clean-update" {
		if exe, err := os.Executable(); err == nil && validUpdateDir(exe, os.Args[2]) {
			go func(dir string) {
				for range 20 {
					os.Remove(filepath.Join(dir, "previous.exe"))
					os.Remove(filepath.Join(dir, "helper.exe"))
					if os.Remove(dir) == nil {
						return
					}
					time.Sleep(250 * time.Millisecond)
				}
			}(os.Args[2])
		}
	}
	return false
}

func validUpdateDir(exe, dir string) bool {
	dir = filepath.Clean(dir)
	return filepath.IsAbs(dir) && strings.EqualFold(filepath.Dir(dir), filepath.Dir(exe)) &&
		strings.HasPrefix(filepath.Base(dir), updatePrefix)
}

func applyUpdate(exe, parent string) error {
	helper, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(helper)
	pid, err := strconv.ParseUint(parent, 10, 32)
	if err != nil || pid == 0 || !filepath.IsAbs(exe) || !validUpdateDir(exe, dir) {
		return errors.New("invalid updater arguments")
	}
	const synchronize = 0x00100000
	handle, err := syscall.OpenProcess(synchronize, false, uint32(pid))
	if err == nil {
		defer syscall.CloseHandle(handle)
		wait, err := syscall.WaitForSingleObject(handle, 15000)
		if wait != 0 {
			return fmt.Errorf("could not wait for overlay to close (%d): %v", wait, err)
		}
	} else if !errors.Is(err, syscall.Errno(87)) { // process already exited
		return err
	}
	return replaceUpdate(exe, dir, func() error {
		cmd := exec.Command(exe, "--clean-update", dir)
		if err := cmd.Start(); err != nil {
			return err
		}
		cmd.Process.Release()
		return nil
	})
}

func replaceUpdate(exe, dir string, restart func() error) error {
	previous := filepath.Join(dir, "previous.exe")
	if err := os.Rename(exe, previous); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(dir, "new.exe"), exe); err != nil {
		return errors.Join(err, os.Rename(previous, exe))
	}
	if err := restart(); err != nil {
		return errors.Join(err, os.Remove(exe), os.Rename(previous, exe))
	}
	return nil
}
