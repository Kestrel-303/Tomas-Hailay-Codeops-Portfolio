// Package storage keeps uploaded files on local disk. Writes go to a
// temporary file first and are renamed into place only when complete, so
// a reader never sees half a file and a crash leaves only temp files,
// which the sweep removes.
package storage

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Errors callers map to HTTP answers.
var (
	ErrNotFound        = errors.New("storage: object not found")
	ErrTooLarge        = errors.New("storage: object is larger than allowed")
	ErrBadKey          = errors.New("storage: invalid object key")
	ErrUnsupportedType = errors.New("storage: unsupported file type")
)

// Object describes a stored file.
type Object struct {
	Key         string    `json:"key"`
	Size        int64     `json:"size"`
	ContentType string    `json:"content_type"`
	ModTime     time.Time `json:"mod_time"`
}

// Store is what the rest of the program needs from file storage. A cloud
// bucket could implement it later without callers changing.
type Store interface {
	Put(key string, r io.Reader, maxBytes int64) (Object, error)
	Open(key string) (io.ReadSeekCloser, Object, error)
	Delete(key string) error
	List() ([]Object, error)
}

// Keys are flat names: no slashes, no leading dot, so a key can never
// climb out of the storage directory.
var validKey = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

const tmpDir = ".tmp"

// Local stores objects as files in one directory.
type Local struct {
	dir string
}

// NewLocal creates dir (and its temp folder) if needed.
func NewLocal(dir string) (*Local, error) {
	if err := os.MkdirAll(filepath.Join(dir, tmpDir), 0o750); err != nil {
		return nil, err
	}
	return &Local{dir: dir}, nil
}

func (l *Local) path(key string) (string, error) {
	if !validKey.MatchString(key) || strings.Contains(key, "..") {
		return "", ErrBadKey
	}
	return filepath.Join(l.dir, key), nil
}

// Put streams r into a temp file, refusing more than maxBytes, then
// renames it to key.
func (l *Local) Put(key string, r io.Reader, maxBytes int64) (Object, error) {
	final, err := l.path(key)
	if err != nil {
		return Object{}, err
	}
	tmp, err := os.CreateTemp(filepath.Join(l.dir, tmpDir), "upload-*")
	if err != nil {
		return Object{}, err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	n, err := io.Copy(tmp, io.LimitReader(r, maxBytes+1))
	if err != nil {
		cleanup()
		return Object{}, err
	}
	if n > maxBytes {
		cleanup()
		return Object{}, ErrTooLarge
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return Object{}, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return Object{}, err
	}
	if err := os.Rename(tmpName, final); err != nil {
		os.Remove(tmpName)
		return Object{}, fmt.Errorf("storage: rename into place: %w", err)
	}
	return l.stat(key, final)
}

// Open returns the file for reading. The caller closes it.
func (l *Local) Open(key string) (io.ReadSeekCloser, Object, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, Object{}, err
	}
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, Object{}, ErrNotFound
	}
	if err != nil {
		return nil, Object{}, err
	}
	obj, err := l.stat(key, p)
	if err != nil {
		f.Close()
		return nil, Object{}, err
	}
	return f, obj, nil
}

// Delete removes an object. Deleting a missing key is not an error.
func (l *Local) Delete(key string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// List returns every stored object sorted by key.
func (l *Local) List() ([]Object, error) {
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return nil, err
	}
	var out []Object
	for _, e := range entries {
		if e.IsDir() || !validKey.MatchString(e.Name()) {
			continue
		}
		obj, err := l.stat(e.Name(), filepath.Join(l.dir, e.Name()))
		if err != nil {
			continue
		}
		out = append(out, obj)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (l *Local) stat(key, p string) (Object, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return Object{}, err
	}
	return Object{Key: key, Size: fi.Size(), ContentType: ContentTypeFor(key), ModTime: fi.ModTime().UTC()}, nil
}

// ContentTypeFor guesses a type from the key's extension.
func ContentTypeFor(key string) string {
	if ct := mime.TypeByExtension(filepath.Ext(key)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

// SweepOrphans deletes objects no record points to (keep returns false)
// and stale temp files, but only once they are older than grace, so an
// upload whose record is still being saved is not removed.
func (l *Local) SweepOrphans(keep func(key string) bool, grace time.Duration, now time.Time) ([]string, error) {
	objs, err := l.List()
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, o := range objs {
		if keep(o.Key) || now.Sub(o.ModTime) < grace {
			continue
		}
		if err := l.Delete(o.Key); err != nil {
			return removed, err
		}
		removed = append(removed, o.Key)
	}
	tmps, err := os.ReadDir(filepath.Join(l.dir, tmpDir))
	if err != nil {
		return removed, err
	}
	for _, e := range tmps {
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) < grace {
			continue
		}
		if os.Remove(filepath.Join(l.dir, tmpDir, e.Name())) == nil {
			removed = append(removed, tmpDir+"/"+e.Name())
		}
	}
	return removed, nil
}
