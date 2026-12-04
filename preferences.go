package main

import (
	"encoding/json"
	"errors"
	"image"
	"os"
	"path/filepath"
)

type preferences struct {
	Left    bool `json:"left"`
	Percent int  `json:"percent"`
}

func (p preferences) valid() preferences {
	if p.Percent < 50 || p.Percent > 200 {
		p.Percent = 100
	}
	return p
}
func (p preferences) origin(work image.Rectangle, width, margin int) image.Point {
	x := work.Max.X - width - margin
	if p.Left {
		x = work.Min.X + margin
	}
	return image.Pt(x, work.Min.Y+margin)
}
func readPreferences(path string) preferences {
	var p preferences
	if b, e := os.ReadFile(path); e == nil {
		if json.Unmarshal(b, &p) != nil {
			p = preferences{}
		}
	}
	return p.valid()
}
func writePreferences(path string, p preferences) error {
	if path == "" {
		return errors.New("settings directory unavailable")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(p.valid())
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
