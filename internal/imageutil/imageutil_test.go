package imageutil

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func encodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFitWithinUnchangedWhenSmall(t *testing.T) {
	in := encodePNG(t, 100, 100)
	out, w, h, ext, err := FitWithin(in, 8000)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(in, out) {
		t.Error("expected identical bytes when no resize is needed")
	}
	if w != 100 || h != 100 || ext != "png" {
		t.Errorf("got %dx%d ext=%s, want 100x100 png", w, h, ext)
	}
}

func TestFitWithinResizesWide(t *testing.T) {
	in := encodePNG(t, 9000, 100)
	out, w, h, ext, err := FitWithin(in, 8000)
	if err != nil {
		t.Fatal(err)
	}
	if w != 8000 || h != 89 || ext != "jpg" {
		t.Errorf("got %dx%d ext=%s, want 8000x89 jpg", w, h, ext)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("output is not a JPEG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 8000 || b.Dy() != 89 {
		t.Errorf("decoded output is %dx%d", b.Dx(), b.Dy())
	}
}

func TestFitWithinResizesTall(t *testing.T) {
	in := encodePNG(t, 10, 400)
	_, w, h, ext, err := FitWithin(in, 100)
	if err != nil {
		t.Fatal(err)
	}
	if w != 3 || h != 100 || ext != "jpg" {
		t.Errorf("got %dx%d ext=%s, want 3x100 jpg", w, h, ext)
	}
}

func TestFitWithinZeroMaxDimDisablesResize(t *testing.T) {
	in := encodePNG(t, 300, 20)
	out, w, h, ext, err := FitWithin(in, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(in, out) || w != 300 || h != 20 || ext != "png" {
		t.Errorf("got %dx%d ext=%s same=%v", w, h, ext, bytes.Equal(in, out))
	}
}

func TestFitWithinDetectsFormats(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var jbuf, gbuf bytes.Buffer
	if err := jpeg.Encode(&jbuf, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gbuf, img, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		data []byte
		ext  string
	}{{jbuf.Bytes(), "jpg"}, {gbuf.Bytes(), "gif"}} {
		_, _, _, ext, err := FitWithin(tc.data, 8000)
		if err != nil {
			t.Fatal(err)
		}
		if ext != tc.ext {
			t.Errorf("ext=%s want %s", ext, tc.ext)
		}
	}
}

func TestFitWithinRejectsGarbage(t *testing.T) {
	if _, _, _, _, err := FitWithin([]byte("not an image"), 8000); err == nil {
		t.Error("expected decode error")
	}
}

func TestDownload(t *testing.T) {
	body := encodePNG(t, 2, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(body)
		default:
			http.Error(w, "nope", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	data, ct, err := Download(context.Background(), srv.Client(), srv.URL+"/ok")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, body) || ct != "image/png" {
		t.Errorf("unexpected body/content-type: %d bytes, %q", len(data), ct)
	}

	if _, _, err := Download(context.Background(), nil, srv.URL+"/missing"); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Errorf("expected HTTP 404 error, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Download(ctx, srv.Client(), srv.URL+"/ok"); err == nil {
		t.Error("expected error for cancelled context")
	}
}
