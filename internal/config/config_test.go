package config

import (
	"errors"
	"slices"
	"testing"
)

func TestLoadRequiresImageURLAndHost(t *testing.T) {
	t.Setenv("IMAGE_URL", "")
	t.Setenv("MQTT_HOST", "broker")

	if _, err := Load(); !errors.Is(err, ErrMissingEnv) {
		t.Fatalf("got %v; want ErrMissingEnv", err)
	}
}

func TestLoadDefaultsAndCrop(t *testing.T) {
	t.Setenv("IMAGE_URL", "http://camera/snapshot.jpg")
	t.Setenv("MQTT_HOST", "broker")
	t.Setenv("MQTT_PORT", "")
	t.Setenv("INTERVAL", "")
	t.Setenv("IMAGE_CROP", "10, 20,30,40")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Interval != 60 || cfg.MQTTHost != "broker:1883" || !cfg.HASSAutoDiscoveryEnabled {
		t.Fatalf("defaults: got %+v", cfg)
	}
	if !slices.Equal(cfg.ImageCrop, []int{10, 20, 30, 40}) {
		t.Fatalf("crop: got %v", cfg.ImageCrop)
	}

	t.Setenv("IMAGE_CROP", "")
	cfg, err = Load()
	if err != nil || cfg.ImageCrop != nil {
		t.Fatalf("no crop: got %v, %v; want nil, nil", cfg.ImageCrop, err)
	}
}
