// Package storage saves files on a disk. The local disk is built in;
// other disks (S3) implement Disk.
package storage

import (
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Disk stores files by name.
type Disk interface {
	Put(name string, r io.Reader) error
	Open(name string) (io.ReadCloser, error)
	Delete(name string) error
	Exists(name string) bool
	URL(name string) string
}

// ErrBadName means the name tries to leave the disk's folder.
var ErrBadName = errors.New("storage: file name is not allowed")

// Local keeps files in a folder. BaseURL is where they are served, if public.
type Local struct {
	Root    string
	BaseURL string
}

func (l Local) path(name string) (string, error) {
	clean := path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	if strings.Contains(name, "..") || clean == "/" {
		return "", ErrBadName
	}
	return filepath.Join(l.Root, filepath.FromSlash(clean)), nil
}

// Put writes a file, creating folders as needed. It writes to a temporary
// file first, so readers never see half a file.
func (l Local) Put(name string, r io.Reader) error {
	p, err := l.path(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".upload-*")
	if err != nil {
		return err
	}
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func (l Local) Open(name string) (io.ReadCloser, error) {
	p, err := l.path(name)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

func (l Local) Delete(name string) error {
	p, err := l.path(name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (l Local) Exists(name string) bool {
	p, err := l.path(name)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

func (l Local) URL(name string) string {
	return strings.TrimSuffix(l.BaseURL, "/") + "/" + strings.TrimPrefix(path.Clean("/"+name), "/")
}
