package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceUpdate(t *testing.T) {
	for _, fail := range []bool{false, true} {
		dir := t.TempDir()
		path := filepath.Join(dir, "installed.exe")
		stage, err := os.MkdirTemp(dir, updatePrefix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("previous"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stage, "new.exe"), []byte("next"), 0600); err != nil {
			t.Fatal(err)
		}
		err = replaceUpdate(path, stage, func() error {
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "next" {
				t.Fatalf("launch saw %q (%v)", data, err)
			}
			if fail {
				return errors.New("launch failed")
			}
			return nil
		})
		if (err != nil) != fail {
			t.Fatalf("unexpected installation result: %v", err)
		}
		data, err := os.ReadFile(path)
		want := "next"
		if fail {
			want = "previous"
		}
		if err != nil || string(data) != want {
			t.Fatalf("installed %q, want %q (%v)", data, want, err)
		}
	}
}
