package files

import (
	"bytes"
	"errors"
	"image"
	_ "image/jpeg" // the types a picture may have
	_ "image/png"
	"io"
	"net/http"

	"hms/internal/httpx"
	"hms/internal/validate"
)

// Wider pictures could use up the server's memory: a small file can unpack to a huge one.
const maxSide = 4000

var kinds = map[string]struct{ mime, ext string }{"png": {"image/png", "png"}, "jpeg": {"image/jpeg", "jpg"}}

func badImage(problem string) error { return httpx.Invalid(validate.Fields{"image": problem}) }

// Image reads an uploaded picture. Its content decides the type, not what the browser calls it.
// SVG is refused: it can carry scripts.
func Image(w http.ResponseWriter, r *http.Request, limit int64) (data []byte, mime, ext string, err error) {
	data, err = io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return nil, "", "", &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "too_large", Message: "The picture is too large."}
	}
	if err != nil {
		return nil, "", "", &httpx.Error{Status: http.StatusBadRequest, Code: "bad_upload", Message: "The upload was cut off. Please try again."}
	}
	c, format, err := image.DecodeConfig(bytes.NewReader(data))
	t, ok := kinds[format]
	if err != nil || !ok {
		return nil, "", "", badImage("Choose a PNG or JPEG picture.")
	}
	if c.Width > maxSide || c.Height > maxSide || c.Width < 1 || c.Height < 1 {
		return nil, "", "", badImage("The picture may be at most 4000 pixels wide and tall.")
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return nil, "", "", badImage("This picture is damaged. Choose another.")
	}
	return data, t.mime, t.ext, nil
}
