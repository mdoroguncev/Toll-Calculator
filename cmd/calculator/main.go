package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/mdoroguncev/toll-calculator/internal/aggregator/client"
	"github.com/mdoroguncev/toll-calculator/internal/calculator"
	"github.com/mdoroguncev/toll-calculator/internal/config"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
	if err := config.LoadDotEnv(); err != nil {
		log.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil)).With("service", "distance_calculator")
	slog.SetDefault(logger)

	var (
		kafkaBrokers = config.Get("KAFKA_BROKERS", "localhost:9092")
		kafkaTopic   = config.Get("KAFKA_TOPIC", "obuData")
		kafkaGroup   = config.Get("CALC_KAFKA_GROUP", "distance-calculator")
	)
	var (
		err error
		svc calculator.Service
	)

	grpcClient, err := client.NewGRPCClient(config.Get("AGG_GRPC_URL", "127.0.0.1:3001"))
	if err != nil {
		log.Fatal(err)
	}

	svc = calculator.NewService(grpcClient)
	svc = calculator.NewLogMiddleware(svc)

	kafkaConsumer, err := calculator.NewConsumer(kafkaBrokers, kafkaTopic, kafkaGroup, svc, grpcClient)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		mux := http.NewServeMux()
		mux.Handle("/metrics", promhttp.Handler())
		slog.Info("starting metrics server", "addr", ":4001")

		if err := http.ListenAndServe(":4001", mux); err != nil && err != http.ErrServerClosed {
			slog.Error("metrics server failed", "err", err)
		}
	}()

	startErr := kafkaConsumer.Start(ctx)

	if err := kafkaConsumer.Close(); err != nil {
		slog.Error("failed to close kafka consumer", "err", err)
	}
	if err = grpcClient.Close(); err != nil {
		slog.Error("failed to close grpc client", "err", err)
	}
	if startErr != nil {
		slog.Error("consumer failed", "err", startErr)
		os.Exit(1)
	}
	slog.Info("calculator stopped")
}
