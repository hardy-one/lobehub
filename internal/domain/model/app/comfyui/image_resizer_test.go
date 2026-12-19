package comfyui

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"testing"
)

func TestImageResizerWithinLimitsIsUnchanged(t *testing.T) {
	resizer := NewImageResizer()
	tests := []struct {
		width, height int
		architecture  Architecture
	}{
		{1024, 768, ArchitectureFLUX},
		{1440, 256, ArchitectureFLUX},
		{256, 1440, ArchitectureFLUX},
		{1000, 600, ArchitectureFLUX},
		{512, 512, ArchitectureSD1},
		{768, 768, ArchitectureSD1},
		{256, 256, ArchitectureSD1},
		{1024, 1024, ArchitectureSD3},
		{1024, 1024, ArchitectureSDXL},
		{2048, 512, ArchitectureSDXL},
	}
	for _, test := range tests {
		result, err := resizer.CalculateTargetDimensions(test.width, test.height, test.architecture)
		if err != nil {
			t.Fatalf("%s %dx%d error = %v", test.architecture, test.width, test.height, err)
		}
		if result.NeedsResize || result.Width != test.width || result.Height != test.height {
			t.Errorf("%s %dx%d = %+v, want unchanged", test.architecture, test.width, test.height, result)
		}
	}
}

func TestImageResizerScalesAndClamps(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		architecture  Architecture
		wantWidth     int
		wantHeight    int
		wantResize    bool
	}{
		{"flux wide downscale", 2000, 800, ArchitectureFLUX, 1440, 576, true},
		{"flux hd downscale to step", 1920, 1080, ArchitectureFLUX, 1440, 800, true},
		{"flux small upscale", 100, 200, ArchitectureFLUX, 256, 512, true},
		{"flux large square", 10000, 10000, ArchitectureFLUX, 1440, 1440, true},
		{"flux ratio wide", 3000, 1000, ArchitectureFLUX, 1440, 480, true},
		{"sd1 downscale", 1000, 800, ArchitectureSD1, 768, 614, true},
		{"sd1 upscale", 100, 200, ArchitectureSD1, 256, 512, true},
		{"sd3 downscale", 3000, 2000, ArchitectureSD3, 2048, 1365, true},
		{"sd3 upscale", 300, 400, ArchitectureSD3, 512, 683, true},
		{"sdxl downscale", 2500, 2500, ArchitectureSDXL, 2048, 2048, true},
		{"sdxl upscale", 400, 300, ArchitectureSDXL, 683, 512, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := DefaultImageResizer.CalculateTargetDimensions(
				test.width,
				test.height,
				test.architecture,
			)
			if err != nil {
				t.Fatalf("CalculateTargetDimensions error = %v", err)
			}
			if result.NeedsResize != test.wantResize ||
				result.Width != test.wantWidth ||
				result.Height != test.wantHeight {
				t.Fatalf(
					"result = %+v, want width=%d height=%d resize=%v",
					result,
					test.wantWidth,
					test.wantHeight,
					test.wantResize,
				)
			}
		})
	}
}

func TestImageResizerFluxStepAndRatios(t *testing.T) {
	limits, ok := DefaultImageResizer.GetModelLimits(ArchitectureFLUX)
	if !ok || limits.Max != 1440 || limits.Min != 256 || limits.Step != 32 {
		t.Fatalf("FLUX limits = %+v", limits)
	}
	result, err := DefaultImageResizer.CalculateTargetDimensions(2100, 900, ArchitectureFLUX)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if !result.NeedsResize || result.Width > 1440 || result.Height > 1440 ||
		result.Width%32 != 0 || result.Height%32 != 0 {
		t.Fatalf("result = %+v", result)
	}

	originalRatio := 1920.0 / 1080.0
	hd, err := DefaultImageResizer.CalculateTargetDimensions(1920, 1080, ArchitectureFLUX)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if math.Abs(float64(hd.Width)/float64(hd.Height)-originalRatio) >= 0.1 {
		t.Errorf("aspect ratio drift: %+v", hd)
	}
}

func TestImageResizerErrors(t *testing.T) {
	if _, err := DefaultImageResizer.CalculateTargetDimensions(1024, 768, Architecture("UNKNOWN")); err == nil {
		t.Fatal("expected error for unknown architecture")
	}
	for _, dimensions := range [][2]int{{0, 100}, {100, 0}, {-100, 100}, {100, -100}} {
		if _, err := DefaultImageResizer.CalculateTargetDimensions(
			dimensions[0],
			dimensions[1],
			ArchitectureFLUX,
		); err == nil {
			t.Errorf("expected error for dimensions %v", dimensions)
		}
	}
}

func TestDecodeImageInfoAndResizeImage(t *testing.T) {
	pngData := testImageBytes(t, 64, 32, "png")
	info, err := DecodeImageInfo(pngData)
	if err != nil {
		t.Fatalf("DecodeImageInfo png error = %v", err)
	}
	if info.Width != 64 || info.Height != 32 || info.Format != "png" || info.MimeType != "image/png" {
		t.Fatalf("info = %+v", info)
	}

	resized, err := ResizeImage(pngData, 32, 16)
	if err != nil {
		t.Fatalf("ResizeImage error = %v", err)
	}
	resizedInfo, err := DecodeImageInfo(resized)
	if err != nil {
		t.Fatalf("DecodeImageInfo resized error = %v", err)
	}
	if resizedInfo.Width != 32 || resizedInfo.Height != 16 || resizedInfo.Format != "png" {
		t.Fatalf("resizedInfo = %+v", resizedInfo)
	}

	jpegData := testImageBytes(t, 20, 10, "jpeg")
	if info, err := DecodeImageInfo(jpegData); err != nil || info.Format != "jpeg" || info.MimeType != "image/jpeg" {
		t.Fatalf("jpeg info = %+v, %v", info, err)
	}
	gifData := testImageBytes(t, 16, 16, "gif")
	if info, err := DecodeImageInfo(gifData); err != nil || info.Format != "gif" || info.MimeType != "image/gif" {
		t.Fatalf("gif info = %+v, %v", info, err)
	}
}

func TestImageCodecRejectsInvalidData(t *testing.T) {
	if _, err := DecodeImageInfo(nil); err == nil {
		t.Fatal("expected error for empty bytes")
	}
	if _, err := DecodeImageInfo([]byte("not an image")); err == nil {
		t.Fatal("expected error for invalid image")
	}
	if _, err := ResizeImage([]byte("not an image"), 10, 10); err == nil {
		t.Fatal("expected error for invalid resize input")
	}
	pngData := testImageBytes(t, 4, 4, "png")
	if _, err := ResizeImage(pngData, 0, 4); err == nil {
		t.Fatal("expected error for non-positive target")
	}
}

func testImageBytes(t *testing.T, width, height int, format string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buffer bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&buffer, img)
	case "jpeg":
		err = jpeg.Encode(&buffer, img, nil)
	case "gif":
		err = gif.Encode(&buffer, img, nil)
	default:
		t.Fatalf("unsupported test format %q", format)
	}
	if err != nil {
		t.Fatalf("encode %s: %v", format, err)
	}
	return buffer.Bytes()
}
