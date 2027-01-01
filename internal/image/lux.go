package image

import (
	"fmt"
	"image"
	_ "image/jpeg" // register the JPEG decoder for image.Decode
	_ "image/png"  // register the PNG decoder for image.Decode
	"math"
)

// Lux calculation parameters.
const (
	luxScale        = 9500 // Empirical scaling factor (adjust based on calibration)
	srgbThreshold   = 0.04045
	srgbLinearScale = 12.92
	srgbExpScale    = 1.055
	srgbExpOffset   = 0.055
	srgbGamma       = 2.4
	scale           = 65535.0
	rWeight         = 0.2126
	gWeight         = 0.7152
	bWeight         = 0.0722
	toPercent       = 100
)

// calcLux calculates the average luminance of an image in lux.
func calcLux(img image.Image) (int, error) {
	bounds := img.Bounds()
	if bounds.Empty() {
		return 0, fmt.Errorf("%w to process", ErrEmptyImage)
	}
	width, height := bounds.Dx(), bounds.Dy()

	// Optimized path for RGBA images
	if rgba, ok := img.(*image.RGBA); ok {
		return calcLuxRGBA(rgba, width, height)
	}

	totalBrightness := 0.0
	pixels := width * height

	for y := range height {
		for x := range width {
			r, g, b, _ := img.At(x+bounds.Min.X, y+bounds.Min.Y).RGBA()
			// Convert 16-bit color to linear RGB
			rLinear := srgbToLinear(float64(r) / scale)
			gLinear := srgbToLinear(float64(g) / scale)
			bLinear := srgbToLinear(float64(b) / scale)

			// Calculate luminance using BT.709 coefficients
			totalBrightness += rLinear*rWeight + gLinear*gWeight + bLinear*bWeight
		}
	}

	return scaleLux(totalBrightness, pixels), nil
}

// calcLuxRGBA calculates the average luminance of an RGBA image in lux.
func calcLuxRGBA(img *image.RGBA, width, height int) (int, error) {
	totalBrightness := 0.0
	pixels := width * height

	// Precompute lookup table for 8-bit sRGB to linear conversion
	var srgbToLinearLUT [256]float64
	for i := range srgbToLinearLUT {
		srgbToLinearLUT[i] = srgbToLinear(float64(i) / 255.0)
	}

	for y := range height {
		offset := y * img.Stride
		for x := range width {
			i := offset + x*4
			// Use lookup table for faster conversion
			r := srgbToLinearLUT[img.Pix[i+0]]
			g := srgbToLinearLUT[img.Pix[i+1]]
			b := srgbToLinearLUT[img.Pix[i+2]]

			totalBrightness += r*rWeight + g*gWeight + b*bWeight
		}
	}

	return scaleLux(totalBrightness, pixels), nil
}

// srgbToLinear converts an sRGB color value to linear RGB.
func srgbToLinear(c float64) float64 {
	if c <= srgbThreshold {
		return c / srgbLinearScale
	}
	return math.Pow((c+srgbExpOffset)/srgbExpScale, srgbGamma)
}

// scaleLux scales the average brightness to lux.
func scaleLux(totalBrightness float64, pixels int) int {
	if pixels == 0 {
		return 0
	}
	avgBrightness := totalBrightness / float64(pixels)
	return int(avgBrightness * luxScale)
}
