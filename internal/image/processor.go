// Package image downloads camera snapshots and estimates their brightness in lux.
package image

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // register the JPEG decoder for image.Decode
	_ "image/png"  // register the PNG decoder for image.Decode
	"io"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"dark-detector/internal/config"
)

const (
	cropWidth  = 100
	cropHeight = 100
)

// Errors returned while fetching and cropping images.
var (
	ErrNilContext     = errors.New("nil context provided")
	ErrUnexpectedCode = errors.New("unexpected status code")
	ErrNilImage       = errors.New("image is nil")
	ErrEmptyImage     = errors.New("image has no pixels")
	ErrInvalidCrop    = errors.New("invalid crop dimensions")
	ErrNotCroppable   = errors.New("image type does not support cropping")
)

// Processor downloads an image from a URL, optionally crops it, and
// calculates its luminance.
type Processor struct {
	imageURL   string
	imageCrop  []int
	httpClient *http.Client
	bufferPool *sync.Pool
}

// NewProcessor creates a new Processor instance with the provided configuration.
func NewProcessor(cfg *config.Config) *Processor {
	return &Processor{
		imageURL:  cfg.ImageURL,
		imageCrop: cfg.ImageCrop,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:       100,
				IdleConnTimeout:    90 * time.Second,
				DisableCompression: false,
				MaxConnsPerHost:    10,
				DisableKeepAlives:  false,
				ForceAttemptHTTP2:  true,
			},
		},
		bufferPool: &sync.Pool{
			New: func() any {
				return make([]float64, 0, 1024) // Initial capacity for intermediate calculations
			},
		},
	}
}

// Process processes the image from the URL and calculates its luminance in lux.
func (p *Processor) Process(ctx context.Context) (int, error) {
	if ctx == nil {
		return 0, ErrNilContext
	}

	if _, err := url.Parse(p.imageURL); err != nil {
		return 0, fmt.Errorf("invalid image URL: %w", err)
	}

	img, err := p.downloadImage(ctx)
	if err != nil {
		return 0, fmt.Errorf("error downloading image: %w", err)
	}

	luminance, err := calcLux(img)
	if err != nil {
		return 0, fmt.Errorf("error processing image: %w", err)
	}

	return luminance, nil
}

// downloadImage downloads the image from the URL and decodes it, retrying
// transient failures with exponential backoff.
func (p *Processor) downloadImage(ctx context.Context) (image.Image, error) {
	maxRetries := 3
	var lastErr error

	for attempt := range maxRetries {
		if attempt > 0 {
			backoff := time.Duration(1<<attempt) * time.Second
			log.Printf("Retry attempt %d/%d after %v", attempt+1, maxRetries, backoff)

			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("download canceled: %w", ctx.Err())
			case <-time.After(backoff):
			}
		}

		img, retry, err := p.fetchOnce(ctx)
		if err == nil {
			return img, nil
		}
		if !retry {
			return nil, err
		}
		lastErr = err
	}

	return nil, fmt.Errorf("failed after %d attempts: %w", maxRetries, lastErr)
}

// fetchOnce makes a single download attempt. The response body is closed
// before returning, so failed attempts don't hold connections open until the
// whole retry loop ends. retry reports whether the error is worth retrying.
func (p *Processor) fetchOnce(ctx context.Context) (image.Image, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.imageURL, http.NoBody)
	if err != nil {
		return nil, false, fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("failed to download image: %w", err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			log.Printf("Failed to close image response body: %v", cerr)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, true, fmt.Errorf("%w: %d", ErrUnexpectedCode, resp.StatusCode)
	}

	var reader io.Reader = resp.Body
	if resp.ContentLength > 0 {
		reader = io.LimitReader(resp.Body, resp.ContentLength)
	}

	img, _, err := image.Decode(reader)
	if err != nil {
		return nil, true, fmt.Errorf("failed to decode image: %w", err)
	}

	if p.imageCrop != nil {
		img, err = cropImage(img, p.imageCrop)
		if err != nil {
			return nil, false, fmt.Errorf("failed to crop image: %w", err)
		}
	}

	return img, false, nil
}

// cropImage crops the image based on the provided dimensions.
// if only 2 crop dimensions are not provided, it defaults to cropWidth and cropHeight.
func cropImage(img image.Image, imageCrop []int) (image.Image, error) {
	if img == nil {
		return nil, ErrNilImage
	}

	bounds := img.Bounds()
	if bounds.Empty() {
		return nil, fmt.Errorf("%w to crop", ErrEmptyImage)
	}

	if imageCrop == nil || (len(imageCrop) != 2 && len(imageCrop) != 4) {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCrop, imageCrop)
	}

	var width, height int
	if len(imageCrop) == 4 {
		width = imageCrop[2]
		height = imageCrop[3]
	} else {
		width = cropWidth
		height = cropHeight
	}
	imgBounds := img.Bounds()
	x1 := max(imageCrop[0], imgBounds.Min.X)
	y1 := max(imageCrop[1], imgBounds.Min.Y)
	x2 := min(x1+width, imgBounds.Max.X)
	y2 := min(y1+height, imgBounds.Max.Y)

	newBounds := image.Rect(x1, y1, x2, y2)
	sub, ok := img.(interface {
		SubImage(r image.Rectangle) image.Image
	})
	if !ok {
		return nil, fmt.Errorf("%w: %T", ErrNotCroppable, img)
	}

	return sub.SubImage(newBounds), nil
}
