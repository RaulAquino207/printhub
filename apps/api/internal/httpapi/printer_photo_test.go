package httpapi

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

func pngPhoto(t *testing.T, width int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, width, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// putPhoto uploads data in the given form field.
func (e *testEnv) putPhoto(t *testing.T, id, field string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(field, "photo.png")
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(data)
	mw.Close()
	r := httptest.NewRequest("PUT", "/api/v1/printers/"+id+"/photo", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	e.signedIn.ServeHTTP(rec, r)
	return rec
}

func (e *testEnv) savePhoto(t *testing.T, id string, data []byte) (version string) {
	t.Helper()
	rec := e.putPhoto(t, id, "file", data)
	var saved photoResponse
	if err := json.NewDecoder(rec.Body).Decode(&saved); err != nil || rec.Code != http.StatusOK || saved.PhotoVersion == "" {
		t.Fatalf("save photo: %d %+v, %v", rec.Code, saved, err)
	}
	return saved.PhotoVersion
}

func TestPhotoIsSavedReplacedAndRemoved(t *testing.T) {
	const noPhoto = `"code":"photo_not_found"`
	e := newTestEnv(t)
	e.queueJob(t, "j1", "mono")
	e.want(t, "GET", "/printers/mono", "", 200, `"photoVersion":""`)
	e.want(t, "GET", "/printers/mono/photo", "", 404, noPhoto)

	previous := ""
	for width := 1; width <= 2; width++ {
		photo := pngPhoto(t, width)
		version := e.savePhoto(t, "mono", photo)
		if version == previous {
			t.Errorf("the new photo kept the version %q", version)
		}
		previous = version
		for _, path := range []string{"/printers/mono", "/printers", "/jobs/j1", "/jobs"} {
			e.want(t, "GET", path, "", 200, `"photoVersion":"`+version+`"`)
		}

		rec := serve(t, e.signedIn, "/api/v1/printers/mono/photo")
		if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), photo) {
			t.Errorf("photo: %d with %d bytes, want the one just sent", rec.Code, rec.Body.Len())
		}
		for name, want := range map[string]string{
			"Content-Type":           "image/png",
			"X-Content-Type-Options": "nosniff",
			"Cache-Control":          "private, no-cache",
			"ETag":                   `"` + version + `"`,
		} {
			if got := rec.Header().Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
	}
	if rec := e.post(t, validForm()); !strings.Contains(rec.Body.String(), `"photoVersion":"`+previous+`"`) {
		t.Errorf("new job = %s, want the photo of the printer", rec.Body)
	}

	e.want(t, "DELETE", "/printers/mono/photo", "", 204, "")
	e.want(t, "DELETE", "/printers/mono/photo", "", 204, "")
	e.want(t, "GET", "/printers/mono", "", 200, `"photoVersion":""`)
	e.want(t, "GET", "/printers/mono/photo", "", 404, noPhoto)
}

func TestPhotoIsNotSentAgainWhenTheBrowserHasIt(t *testing.T) {
	e := newTestEnv(t)
	get := func(version string) int {
		r := httptest.NewRequest("GET", "/api/v1/printers/mono/photo", nil)
		r.Header.Set("If-None-Match", `"`+version+`"`)
		rec := httptest.NewRecorder()
		e.signedIn.ServeHTTP(rec, r)
		return rec.Code
	}
	first := e.savePhoto(t, "mono", pngPhoto(t, 1))
	if got := get(first); got != http.StatusNotModified {
		t.Errorf("same version: %d, want 304", got)
	}
	e.savePhoto(t, "mono", pngPhoto(t, 2))
	if got := get(first); got != http.StatusOK {
		t.Errorf("older version: %d, want 200", got)
	}
}

func TestPhotoRefusals(t *testing.T) {
	e := newTestEnv(t)
	photo := pngPhoto(t, 1)
	version := e.savePhoto(t, "mono", photo)
	const unsupported = `"field":"file","reason":"unsupported_image"`
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	overLimit := append(bytes.Clone(photo), make([]byte, printer.MaxPhotoBytes)...)

	for _, test := range []struct {
		name, id, field string
		data            []byte
		status          int
		part            string
	}{
		{"too large", "mono", "file", overLimit, 413, `"code":"file_too_large"`},
		{"far too large", "mono", "file", make([]byte, printer.MaxPhotoBytes+2*multipartOverhead), 413, `"code":"file_too_large"`},
		{"not an image", "mono", "file", []byte("<html>"), 422, unsupported},
		{"incomplete jpeg", "mono", "file", jpg.Bytes()[:jpg.Len()-1], 422, unsupported},
		{"incomplete png", "mono", "file", photo[:len(photo)-1], 422, unsupported},
		{"incomplete webp", "mono", "file", []byte("RIFF\x1a\x00\x00\x00WEBPVP8L"), 422, unsupported},
		{"webp with an incomplete image", "mono", "file", []byte("RIFF\x0c\x00\x00\x00WEBPVP8L\x0d\x00\x00\x00"), 422, unsupported},
		{"webp without its last byte", "mono", "file", []byte("RIFF\x19\x00\x00\x00WEBPVP8L\x0d\x00\x00\x00\x2f\x00\x00\x00\x10\x07\x10\x11\x11\x88\x88\xfe\x07"), 422, unsupported},
		{"webp with a short header", "mono", "file", []byte("RIFF\x22\x00\x00\x00WEBPVP8X\x08\x00\x00\x00" + strings.Repeat("\x00", 8) + "VP8L\x06\x00\x00\x00\x2f\x00\x00\x00\x00\x00"), 422, unsupported},
		{"webp with too many pixels", "mono", "file", []byte("RIFF\x12\x00\x00\x00WEBPVP8L\x06\x00\x00\x00\x2f\xff\xff\xff\x0f\x00"), 422, `"field":"file","reason":"too_many_pixels"`},
		{"no file", "mono", "other", photo, 422, `"field":"file","reason":"required"`},
		{"no printer", "nope", "file", photo, 404, notFound},
	} {
		rec := e.putPhoto(t, test.id, test.field, test.data)
		if rec.Code != test.status || !strings.Contains(rec.Body.String(), test.part) {
			t.Errorf("%s: got %d %s, want %d %s", test.name, rec.Code, rec.Body, test.status, test.part)
		}
	}
	e.want(t, "PUT", "/printers/mono/photo", "{}", 400, invalidRequest)
	e.want(t, "DELETE", "/printers/nope/photo", "", 404, notFound)
	e.want(t, "GET", "/printers/nope/photo", "", 404, `"code":"photo_not_found"`)
	e.want(t, "GET", "/printers/mono", "", 200, `"photoVersion":"`+version+`"`) // the good photo stays
	if rec := serve(t, e.signedIn, "/api/v1/printers/mono/photo"); !bytes.Equal(rec.Body.Bytes(), photo) {
		t.Errorf("a refused photo changed the saved one: %d with %d bytes", rec.Code, rec.Body.Len())
	}
}
