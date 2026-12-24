package storage

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
)

// imageTypes maps the sniffed content type to the extension we store.
// The client's file name and Content-Type are never trusted.
var imageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

// SniffImage looks at the first bytes of a file and returns its type and
// extension, or ErrUnsupportedType.
func SniffImage(head []byte) (contentType, ext string, err error) {
	ct := http.DetectContentType(head)
	ext, ok := imageTypes[ct]
	if !ok {
		return "", "", ErrUnsupportedType
	}
	return ct, ext, nil
}

// SaveImage sniffs r, picks a random key such as dish_3f9a...c2.png and
// stores it. The key is random so file names cannot be guessed or clash.
func SaveImage(s Store, prefix string, r io.Reader, maxBytes int64) (Object, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return Object{}, err
	}
	head = head[:n]
	_, ext, err := SniffImage(head)
	if err != nil {
		return Object{}, err
	}
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return Object{}, err
	}
	key := prefix + "_" + hex.EncodeToString(b) + ext
	return s.Put(key, io.MultiReader(bytes.NewReader(head), r), maxBytes)
}

// memoryLimit is how much of a multipart form is held in RAM; the rest
// spills to temp files, which RemoveAll deletes.
const memoryLimit = 1 << 20

// FormFile reads one file field from a multipart request. The body is
// capped with MaxBytesReader first. The returned cleanup removes any temp
// files ParseMultipartForm created and must always be called.
func FormFile(w http.ResponseWriter, r *http.Request, field string, maxBytes int64) (multipart.File, *multipart.FileHeader, func(), error) {
	noop := func() {}
	// Leave room for the multipart boundaries and headers around the file.
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+64<<10)
	if err := r.ParseMultipartForm(memoryLimit); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, nil, noop, ErrTooLarge
		}
		return nil, nil, noop, err
	}
	cleanup := func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}
	f, hdr, err := r.FormFile(field)
	if err != nil {
		cleanup()
		return nil, nil, noop, err
	}
	return f, hdr, func() { f.Close(); cleanup() }, nil
}
