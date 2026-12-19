package comfyui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
)

// DecodedImageInfo describes one decoded image without retaining pixels.
type DecodedImageInfo struct {
	Width    int
	Height   int
	Format   string
	MimeType string
}

// DecodeImageInfo reads image dimensions, format and MIME type from raw bytes.
// Supported formats are the Go standard library codecs (PNG, JPEG, GIF); this
// replaces the baseline's sharp metadata() call without adding dependencies.
func DecodeImageInfo(data []byte) (DecodedImageInfo, error) {
	if len(data) == 0 {
		return DecodedImageInfo{}, fmt.Errorf("empty image data")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return DecodedImageInfo{}, fmt.Errorf("decode image config: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return DecodedImageInfo{}, fmt.Errorf("invalid image dimensions %dx%d", config.Width, config.Height)
	}
	return DecodedImageInfo{
		Width:    config.Width,
		Height:   config.Height,
		Format:   format,
		MimeType: imageMimeType(format, data),
	}, nil
}

// ResizeImage decodes data and scales it to width x height using bilinear
// sampling, returning PNG bytes. It is the dependency-free replacement for the
// baseline sharp(buffer).resize(...).toBuffer() path.
func ResizeImage(data []byte, width, height int) ([]byte, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("target image dimensions must be positive")
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	resized := resizeBilinear(source, width, height)
	var output bytes.Buffer
	if err := png.Encode(&output, resized); err != nil {
		return nil, fmt.Errorf("encode resized image: %w", err)
	}
	return output.Bytes(), nil
}

func imageMimeType(format string, data []byte) string {
	switch format {
	case "png":
		return "image/png"
	case "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	}
	if len(data) > 0 {
		if detected := http.DetectContentType(data); detected != "application/octet-stream" {
			return detected
		}
	}
	return "application/octet-stream"
}

func resizeBilinear(source image.Image, width, height int) *image.RGBA {
	src := toRGBA(source)
	srcWidth := src.Bounds().Dx()
	srcHeight := src.Bounds().Dy()
	dst := image.NewRGBA(image.Rect(0, 0, width, height))

	for y := 0; y < height; y++ {
		srcY := (float64(y)+0.5)*float64(srcHeight)/float64(height) - 0.5
		y0, y1, wy := sampleBracket(srcY, srcHeight)
		for x := 0; x < width; x++ {
			srcX := (float64(x)+0.5)*float64(srcWidth)/float64(width) - 0.5
			x0, x1, wx := sampleBracket(srcX, srcWidth)

			c00 := src.RGBAAt(x0, y0)
			c10 := src.RGBAAt(x1, y0)
			c01 := src.RGBAAt(x0, y1)
			c11 := src.RGBAAt(x1, y1)

			topR := float64(c00.R)*(1-wx) + float64(c10.R)*wx
			topG := float64(c00.G)*(1-wx) + float64(c10.G)*wx
			topB := float64(c00.B)*(1-wx) + float64(c10.B)*wx
			topA := float64(c00.A)*(1-wx) + float64(c10.A)*wx

			bottomR := float64(c01.R)*(1-wx) + float64(c11.R)*wx
			bottomG := float64(c01.G)*(1-wx) + float64(c11.G)*wx
			bottomB := float64(c01.B)*(1-wx) + float64(c11.B)*wx
			bottomA := float64(c01.A)*(1-wx) + float64(c11.A)*wx

			dst.SetRGBA(x, y, color.RGBA{
				R: clampByte(topR*(1-wy) + bottomR*wy),
				G: clampByte(topG*(1-wy) + bottomG*wy),
				B: clampByte(topB*(1-wy) + bottomB*wy),
				A: clampByte(topA*(1-wy) + bottomA*wy),
			})
		}
	}
	return dst
}

func toRGBA(source image.Image) *image.RGBA {
	if rgba, ok := source.(*image.RGBA); ok {
		return rgba
	}
	bounds := source.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(dst, dst.Bounds(), source, bounds.Min, draw.Src)
	return dst
}

func sampleBracket(value float64, size int) (low, high int, weight float64) {
	low = int(math.Floor(value))
	high = low + 1
	weight = value - float64(low)
	if low < 0 {
		low = 0
	}
	if high < 0 {
		high = 0
	}
	if low >= size {
		low = size - 1
	}
	if high >= size {
		high = size - 1
	}
	return low, high, weight
}

func clampByte(value float64) uint8 {
	rounded := math.Round(value)
	if rounded < 0 {
		return 0
	}
	if rounded > 255 {
		return 255
	}
	return uint8(rounded)
}

// Ensure the standard codecs are linked into image.Decode / DecodeConfig.
var (
	_ = gif.Decode
	_ = jpeg.Decode
	_ = png.Decode
)
