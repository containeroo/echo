package icon

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"strings"
)

const (
	// MaxUploadBytes bounds receiver image uploads before decoding.
	MaxUploadBytes = 1024 * 1024
	// maxRasterDimension bounds decoded image memory.
	maxRasterDimension = 2048
	// storedRasterDimension bounds the longest stored image edge.
	storedRasterDimension = 128
	// SVGType identifies validated vector images.
	SVGType = "image/svg+xml"
	// PNGType identifies normalized raster images.
	PNGType = "image/png"
)

// Normalize converts supported image bytes to a validated SVG or a bounded PNG.
func Normalize(data []byte) (normalizedData []byte, contentType string, err error) {
	if len(data) == 0 || len(data) > MaxUploadBytes {
		return nil, "", errors.New("image must be at most 1 MiB")
	}

	// Ignore an optional UTF-8 BOM and leading whitespace only when detecting XML.
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	if len(trimmed) > 0 && trimmed[0] == '<' {
		normalized, err := ValidateSVG(data)
		return normalized, SVGType, err
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !supportedRaster(format) {
		return nil, "", errors.New("upload SVG, PNG or JPEG (WebP is converted by the browser)")
	}

	if !validRasterDimensions(cfg) {
		return nil, "", errors.New("image dimensions must not exceed 2048 × 2048")
	}

	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", errors.New("invalid image data")
	}

	normalized := resizeRaster(decoded)
	var out bytes.Buffer
	if err := png.Encode(&out, normalized); err != nil {
		return nil, "", errors.New("unable to encode image")
	}

	return out.Bytes(), PNGType, nil
}

// validRasterDimensions bounds both axes before decoding the image.
func validRasterDimensions(cfg image.Config) bool {
	return cfg.Width > 0 && cfg.Width <= maxRasterDimension &&
		cfg.Height > 0 && cfg.Height <= maxRasterDimension
}

// supportedRaster rejects animation and other registered decoder formats.
func supportedRaster(format string) bool {
	return strings.EqualFold(format, "png") || strings.EqualFold(format, "jpeg")
}

// resizeRaster preserves aspect ratio and alpha while limiting the stored dimensions.
func resizeRaster(src image.Image) image.Image {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	longest := max(w, h)

	if longest <= storedRasterDimension {
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Src)
		return dst
	}

	// Scale both axes by the same ratio, keeping both dimensions at least one pixel.
	width := max(1, w*storedRasterDimension/longest)
	height := max(1, h*storedRasterDimension/longest)
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))

	// Map each destination pixel back to its nearest source pixel, respecting nonzero image origins.
	for y := range height {
		for x := range width {
			dst.Set(x, y, src.At(bounds.Min.X+x*w/width, bounds.Min.Y+y*h/height))
		}
	}

	return dst
}
