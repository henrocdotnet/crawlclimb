// Package imageutil downloads screenshots and scales them to fit a maximum
// dimension, mirroring the sharp-based resize in the reference MCP server.
package imageutil

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/gif"  // register decoder
	"image/jpeg" // decoder + encoder
	"image/png"  // register decoder
	"io"
	"net/http"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp" // register decoder
)

// JPEGQuality is the quality used when a resized image is re-encoded.
const JPEGQuality = 80

// Ensure the decoders stay linked even if the imports above are refactored.
var (
	_ = gif.Decode
	_ = png.Decode
	_ = jpeg.Decode
	_ = webp.Decode
)

// Download fetches url and returns the body and its Content-Type. Any
// non-2xx response is an error.
func Download(ctx context.Context, client *http.Client, url string) ([]byte, string, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", fmt.Errorf("download %s: %w", url, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, "", fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("download %s: %w", url, err)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// FitWithin decodes data (jpeg, png, gif or webp). When either side exceeds
// maxDim the image is scaled down to fit, preserving aspect ratio, and
// re-encoded as JPEG at JPEGQuality; ext is then "jpg". Otherwise the input
// bytes are returned unchanged with ext derived from the detected format
// ("jpg", "png", "gif", "webp"). maxDim <= 0 disables resizing. The returned
// width and height describe the returned image.
func FitWithin(data []byte, maxDim int) (out []byte, w, h int, ext string, err error) {
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, "", fmt.Errorf("decode image: %w", err)
	}
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	ext = extFor(format)
	if maxDim <= 0 || (w <= maxDim && h <= maxDim) {
		return data, w, h, ext, nil
	}

	nw, nh := fit(w, h, maxDim)
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: JPEGQuality}); err != nil {
		return nil, 0, 0, "", fmt.Errorf("encode jpeg: %w", err)
	}
	return buf.Bytes(), nw, nh, "jpg", nil
}

// fit returns the largest size within maxDim that preserves w:h.
func fit(w, h, maxDim int) (int, int) {
	if w >= h {
		return maxDim, max(1, int(float64(h)*float64(maxDim)/float64(w)+0.5))
	}
	return max(1, int(float64(w)*float64(maxDim)/float64(h)+0.5)), maxDim
}

// extFor maps an image.Decode format name to a file extension.
func extFor(format string) string {
	switch format {
	case "jpeg":
		return "jpg"
	case "png", "gif", "webp":
		return format
	default:
		return format
	}
}
