// Command dark-detector estimates ambient light from a camera snapshot and
// publishes it to MQTT as a Home Assistant illuminance sensor.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dark-detector/internal/config"
	"dark-detector/internal/image"
	"dark-detector/internal/mqtt"
)

func main() {
	log.SetFlags(log.Ldate | log.Ltime)
	if err := run(); err != nil {
		log.Printf("Error occurred, shutting down: %v", err)
		os.Exit(1)
	}
}

// run wires everything together; returning (instead of log.Fatal/os.Exit)
// lets the deferred cancel, Disconnect and ticker.Stop run on every path.
func run() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Create and initialize channels
	errChan := make(chan error, 1)
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to get config: %w", err)
	}

	processor := image.NewProcessor(cfg)
	publisher := mqtt.NewPublisher(cfg)
	if err := publisher.Connect(ctx); err != nil {
		return fmt.Errorf("failed to connect to MQTT broker: %w", err)
	}
	defer publisher.Disconnect()
	ticker := time.NewTicker(time.Duration(cfg.Interval) * time.Second)
	defer ticker.Stop()

	// Start processing in background
	go runProcessingLoop(ctx, ticker, processor, publisher, errChan)

	// Handle shutdown gracefully
	select {
	case err := <-errChan:
		return err
	case sig := <-sigChan:
		log.Printf("Received signal %v, shutting down gracefully", sig)
		cancel()
		log.Println("Shutdown complete")
		return nil
	}
}

func runProcessingLoop(
	ctx context.Context,
	ticker *time.Ticker,
	processor *image.Processor,
	publisher *mqtt.Publisher,
	errChan chan<- error,
) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			lux, err := processor.Process(ctx)
			if err != nil {
				errChan <- err
				return
			}
			if err := publisher.PublishLux(ctx, lux); err != nil {
				errChan <- err
				return
			}
		}
	}
}
