package calculator

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/confluentinc/confluent-kafka-go/v2/kafka"
	"github.com/mdoroguncev/toll-calculator/internal/aggregator/client"
	"github.com/mdoroguncev/toll-calculator/internal/types"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Consumer struct {
	consumer    *kafka.Consumer
	calcService Service
	aggClient   client.Client
}

var (
	messagesConsumeCounter = promauto.NewCounter(prometheus.CounterOpts{
		Name: "calculator_messages_consumed_total",
	})
	distanceSentCounter = promauto.NewCounter(prometheus.CounterOpts{
		Name: "calculator_distances_sent_total",
	})
	aggregateErrorsCounter = promauto.NewCounter(prometheus.CounterOpts{
		Name: "calculator_aggregate_errors_total",
	})
)

func NewConsumer(brokers, topic, group string, svc Service, aggClient client.Client) (*Consumer, error) {
	c, err := kafka.NewConsumer(&kafka.ConfigMap{
		"bootstrap.servers":  brokers,
		"group.id":           group,
		"auto.offset.reset":  "earliest",
		"enable.auto.commit": false,
	})

	if err != nil {
		return nil, err
	}

	if err := c.SubscribeTopics([]string{topic}, nil); err != nil {
		return nil, err
	}

	return &Consumer{
		consumer:    c,
		calcService: svc,
		aggClient:   aggClient,
	}, nil
}

func (c *Consumer) Close() error {
	return c.consumer.Close()
}

func (c *Consumer) Start(ctx context.Context) error {
	slog.Info("kafka transport started")
	return c.readMessageLoop(ctx)
}

func (c *Consumer) readMessageLoop(ctx context.Context) error {
	for ctx.Err() == nil {
		msg, err := c.consumer.ReadMessage(100 * time.Millisecond)
		if kerr, ok := err.(kafka.Error); ok && kerr.Code() == kafka.ErrTimedOut {
			continue
		}
		if err != nil {
			slog.Error("kafka consume error", "err", err)
			continue
		}
		messagesConsumeCounter.Inc()
		var data types.OBUData
		if err := json.Unmarshal(msg.Value, &data); err != nil {
			slog.Error("JSON serialization error", "err", err)
			return fmt.Errorf("JSON serialization error, %w", err)
		}

		tp := msg.TopicPartition
		eventID := fmt.Sprintf("%s:%d:%d", *tp.Topic, tp.Partition, tp.Offset)
		distance, err := c.calcService.CalculateDistance(ctx, data, eventID)
		if err != nil {
			slog.Error("calculation error", "err", err)
			return fmt.Errorf("calculation error, %w", err)
		}

		req := types.Distance{
			Value:     distance,
			Unix:      int(time.Now().Unix()),
			OBUID:     data.OBUID,
			EventID:   eventID,
			Latitude:  &data.Lat,
			Longitude: &data.Long,
		}

		for attempt := 1; attempt <= 3; attempt++ {
			ctxTimeout, cancel := context.WithTimeout(ctx, time.Second*2)

			err := c.aggClient.Aggregate(ctxTimeout, req)
			cancel()

			if err == nil {
				distanceSentCounter.Inc()

				_, err := c.consumer.CommitMessage(msg)
				if err != nil {
					slog.Error("failed to commit message", "err", err)
					return fmt.Errorf("failed to commit message, %w", err)
				}

				break
			}

			st, ok := status.FromError(err)
			isTemporary := ok && (st.Code() == codes.Unavailable || st.Code() == codes.DeadlineExceeded)

			if !isTemporary || attempt == 3 {
				aggregateErrorsCounter.Inc()
				slog.Error("aggregate failed", "err", err, "attempt", attempt)

				if ctx.Err() != nil {
					return nil
				}
				return fmt.Errorf("failed to aggregate after %d attempts: %w", attempt, err)
			}

			select {
			case <-ctx.Done():
				return nil
			case <-time.After(500 * time.Millisecond):
			}

		}
	}
	return nil
}
