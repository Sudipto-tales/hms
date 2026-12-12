package files

import (
	"bytes"
	"errors"
	"io"
	"net/http"

	"hms/internal/httpx"
	"hms/internal/validate"
)

// Document reads an uploaded proof: a PNG or JPEG picture, or a PDF. The content decides the type.
func Document(w http.ResponseWriter, r *http.Request, limit int64) (data []byte, mime, ext string, err error) {
	data, err = io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return nil, "", "", &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "too_large", Message: "The file is too large."}
	}
	if err != nil {
		return nil, "", "", &httpx.Error{Status: http.StatusBadRequest, Code: "bad_upload", Message: "The upload was cut off. Please try again."}
	}
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		if !bytes.Contains(data[max(0, len(data)-1024):], []byte("%%EOF")) {
			return nil, "", "", httpx.Invalid(validate.Fields{"file": "This PDF is damaged. Choose another."})
		}
		return data, "application/pdf", "pdf", nil
	}
	r.Body = io.NopCloser(bytes.NewReader(data))
	data, mime, ext, err = Image(w, r, limit)
	var bad *httpx.Error
	if errors.As(err, &bad) && bad.Fields["image"] != "" {
		problem := bad.Fields["image"]
		if problem == "Choose a PNG or JPEG picture." {
			problem = "Choose a PNG or JPEG picture, or a PDF."
		}
		return nil, "", "", httpx.Invalid(validate.Fields{"file": problem})
	}
	return data, mime, ext, err
}
