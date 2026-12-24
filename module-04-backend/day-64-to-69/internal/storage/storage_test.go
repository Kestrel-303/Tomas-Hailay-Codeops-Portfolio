package storage

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPutOpenDeleteList(t *testing.T) {
	s, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	obj, err := s.Put("menu.json", strings.NewReader("shiro"), 100)
	if err != nil || obj.Size != 5 || obj.ContentType != "application/json" {
		t.Fatalf("put: %+v %v", obj, err)
	}
	f, _, err := s.Open("menu.json")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "shiro" {
		t.Fatalf("read %q", b)
	}
	list, _ := s.List()
	if len(list) != 1 {
		t.Fatalf("list: %+v", list)
	}
	if err := s.Delete("menu.json"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("menu.json"); err != nil {
		t.Fatal("second delete should be a no-op")
	}
	if _, _, err := s.Open("menu.json"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestPutRefusesBadKeysAndBigFiles(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewLocal(dir)
	for _, key := range []string{"../escape", ".hidden", "a/b", "UPPER.png", ""} {
		if _, err := s.Put(key, strings.NewReader("x"), 10); !errors.Is(err, ErrBadKey) {
			t.Errorf("%q: want ErrBadKey, got %v", key, err)
		}
	}
	if _, err := s.Put("big.bin", strings.NewReader(strings.Repeat("x", 11)), 10); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "big.bin")); !os.IsNotExist(err) {
		t.Fatal("oversized file was kept")
	}
	tmps, _ := os.ReadDir(filepath.Join(dir, tmpDir))
	if len(tmps) != 0 {
		t.Fatalf("temp file left behind: %v", tmps)
	}
}

func TestSaveImageSniffsContent(t *testing.T) {
	s, _ := NewLocal(t.TempDir())
	obj, err := SaveImage(s, "dish", bytes.NewReader(pngBytes(t)), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(obj.Key, "dish_") || !strings.HasSuffix(obj.Key, ".png") || obj.ContentType != "image/png" {
		t.Fatalf("got %+v", obj)
	}
	// A script renamed to .png is still text.
	if _, err := SaveImage(s, "dish", strings.NewReader("<script>alert(1)</script>"), 1<<20); !errors.Is(err, ErrUnsupportedType) {
		t.Fatalf("want ErrUnsupportedType, got %v", err)
	}
}

func TestSweepOrphans(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewLocal(dir)
	for _, k := range []string{"kept.png", "orphan.png", "fresh.png"} {
		if _, err := s.Put(k, strings.NewReader("x"), 10); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, k := range []string{"kept.png", "orphan.png"} {
		os.Chtimes(filepath.Join(dir, k), old, old)
	}
	stale := filepath.Join(dir, tmpDir, "upload-123")
	os.WriteFile(stale, []byte("half"), 0o600)
	os.Chtimes(stale, old, old)

	removed, err := s.SweepOrphans(func(k string) bool { return k == "kept.png" }, time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(removed, ",") != "orphan.png,.tmp/upload-123" {
		t.Fatalf("removed %v", removed)
	}
	list, _ := s.List()
	if len(list) != 2 {
		t.Fatalf("left %+v", list)
	}
}

func multipartRequest(t *testing.T, field string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile(field, "photo.png")
	fw.Write(content)
	mw.Close()
	req := httptest.NewRequest("POST", "/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestFormFile(t *testing.T) {
	img := pngBytes(t)
	req := multipartRequest(t, "image", img)
	f, hdr, cleanup, err := FormFile(httptest.NewRecorder(), req, "image", 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	got, _ := io.ReadAll(f)
	if !bytes.Equal(got, img) || hdr.Filename != "photo.png" {
		t.Fatal("file content mismatch")
	}

	big := multipartRequest(t, "image", bytes.Repeat([]byte("x"), 200<<10))
	if _, _, cleanup, err := FormFile(httptest.NewRecorder(), big, "image", 100<<10); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("want ErrTooLarge, got %v", err)
	} else {
		cleanup()
	}

	wrong := multipartRequest(t, "photo", img)
	if _, _, cleanup, err := FormFile(httptest.NewRecorder(), wrong, "image", 1<<20); err == nil {
		t.Fatal("missing field accepted")
	} else {
		cleanup()
	}
}
