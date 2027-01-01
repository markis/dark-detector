package image

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func solid(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}

	return img
}

func pngBytes(t *testing.T, img image.Image) []byte {
	t.Helper()

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	return buf.Bytes()
}

func newTestProcessor(url string, crop []int) *Processor {
	return &Processor{imageURL: url, imageCrop: crop, httpClient: &http.Client{Timeout: 5 * time.Second}}
}

func TestCalcLux(t *testing.T) {
	t.Parallel()

	black, err := calcLux(solid(4, 4, color.Black))
	if err != nil || black != 0 {
		t.Fatalf("black: got %d, %v; want 0, nil", black, err)
	}

	white, err := calcLux(solid(4, 4, color.White))
	if err != nil || white != luxScale {
		t.Fatalf("white: got %d, %v; want %d, nil", white, err, luxScale)
	}

	if _, err := calcLux(image.NewRGBA(image.Rect(0, 0, 0, 0))); !errors.Is(err, ErrEmptyImage) {
		t.Fatalf("empty: got %v; want ErrEmptyImage", err)
	}
}

func TestCropImage(t *testing.T) {
	t.Parallel()

	img := solid(200, 150, color.White)

	got, err := cropImage(img, []int{10, 20, 30, 40})
	if err != nil {
		t.Fatalf("crop: %v", err)
	}
	if want := image.Rect(10, 20, 40, 60); got.Bounds() != want {
		t.Fatalf("bounds: got %v; want %v", got.Bounds(), want)
	}

	// Two values use the default size, clamped to the image.
	got, err = cropImage(img, []int{150, 100})
	if err != nil {
		t.Fatalf("crop default: %v", err)
	}
	if want := image.Rect(150, 100, 200, 150); got.Bounds() != want {
		t.Fatalf("default bounds: got %v; want %v", got.Bounds(), want)
	}

	if _, err := cropImage(img, []int{1, 2, 3}); !errors.Is(err, ErrInvalidCrop) {
		t.Fatalf("3 values: got %v; want ErrInvalidCrop", err)
	}
	if _, err := cropImage(nil, []int{0, 0}); !errors.Is(err, ErrNilImage) {
		t.Fatalf("nil image: got %v; want ErrNilImage", err)
	}
}

func TestProcessRetriesThenSucceeds(t *testing.T) {
	t.Parallel()

	body := pngBytes(t, solid(8, 8, color.White))
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)

	lux, err := newTestProcessor(srv.URL, nil).Process(context.Background())
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if lux != luxScale {
		t.Fatalf("lux: got %d; want %d", lux, luxScale)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("requests: got %d; want 2 (one retry)", n)
	}
}

func TestProcessCropErrorIsNotRetried(t *testing.T) {
	t.Parallel()

	body := pngBytes(t, solid(8, 8, color.White))
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)

	_, err := newTestProcessor(srv.URL, []int{1, 2, 3}).Process(context.Background())
	if !errors.Is(err, ErrInvalidCrop) {
		t.Fatalf("got %v; want ErrInvalidCrop", err)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("requests: got %d; want 1", n)
	}
}

func TestProcessHonorsCanceledContext(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	t.Cleanup(cancel)

	_, err := newTestProcessor(srv.URL, nil).Process(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v; want context.DeadlineExceeded", err)
	}
}
