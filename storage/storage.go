// Package storage saves files on a disk. The local disk is built in;
// other disks (S3) implement Disk.
package storage

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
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
	// PublicTenants lets Public serve the tenants/ folder too, where
	// ForTenant and tenant.Path keep each tenant's files. Turn it on only
	// when every file there may be seen by anyone who has its name.
	PublicTenants bool
}

// rel turns name into a clean path inside the disk, or ErrBadName.
func rel(name string) (string, error) {
	if strings.Contains(name, "..") || strings.ContainsRune(name, 0) {
		return "", ErrBadName
	}
	clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, "\\", "/")), "/")
	if clean == "" || clean == "." {
		return "", ErrBadName
	}
	return clean, nil
}

// root opens the disk's folder with os.Root, so no name and no symlink inside
// the folder can reach a file outside it.
func (l Local) root() (*os.Root, error) {
	if err := os.MkdirAll(l.Root, 0o750); err != nil {
		return nil, err
	}
	return os.OpenRoot(l.Root)
}

// Put writes a file, creating folders as needed. It writes to a temporary
// file first, so readers never see half a file.
func (l Local) Put(name string, r io.Reader) error {
	p, err := rel(name)
	if err != nil {
		return err
	}
	rt, err := l.root()
	if err != nil {
		return err
	}
	defer rt.Close()
	dir := path.Dir(p)
	if dir != "." {
		if err := rt.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	tmp := path.Join(dir, ".upload-"+randomName())
	f, err := rt.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = rt.Rename(tmp, p)
	}
	if err != nil {
		_ = rt.Remove(tmp)
	}
	return err
}

func randomName() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Open opens a file for reading. The caller closes it.
func (l Local) Open(name string) (io.ReadCloser, error) {
	p, err := rel(name)
	if err != nil {
		return nil, err
	}
	rt, err := l.root()
	if err != nil {
		return nil, err
	}
	defer rt.Close() // the open file stays usable
	return rt.Open(p)
}

// Delete removes a file; a missing file is not an error.
func (l Local) Delete(name string) error {
	p, err := rel(name)
	if err != nil {
		return err
	}
	rt, err := l.root()
	if err != nil {
		return err
	}
	defer rt.Close()
	if err := rt.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Exists reports whether the file is there.
func (l Local) Exists(name string) bool {
	p, err := rel(name)
	if err != nil {
		return false
	}
	rt, err := l.root()
	if err != nil {
		return false
	}
	defer rt.Close()
	_, err = rt.Stat(p)
	return err == nil
}

// URL gives the public address of the file under BaseURL. Each part of the
// name is escaped, so spaces, "?" and "#" make a working link.
func (l Local) URL(name string) string {
	parts := strings.Split(strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, "\\", "/")), "/"), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.TrimSuffix(l.BaseURL, "/") + "/" + strings.Join(parts, "/")
}
