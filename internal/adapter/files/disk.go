// Package files stores private uploads.
package files

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Disk keeps files under a root directory (a Docker volume in deployment). Files are written owner-only and never
// served by the API.
type Disk struct{ root string }

// NewDisk creates the root if needed.
func NewDisk(root string) (*Disk, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("upload dir %q: %w", root, err)
	}
	return &Disk{root: root}, nil
}

// Put writes data at key, atomically: a temp file renamed into place, so a crash never leaves half a photo.
func (d *Disk) Put(_ context.Context, key string, data []byte, _ string) error {
	path, err := d.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("make dir for %s: %w", key, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".upload-*")
	if err != nil {
		return fmt.Errorf("temp file for %s: %w", key, err)
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", key, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", key, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("place %s: %w", key, err)
	}
	return nil
}

// path resolves key under the root, refusing anything that would escape it.
func (d *Disk) path(key string) (string, error) {
	clean := filepath.Clean("/" + key)
	if key == "" || strings.Contains(key, "..") || clean == "/" {
		return "", fmt.Errorf("bad file key %q", key)
	}
	return filepath.Join(d.root, clean), nil
}
