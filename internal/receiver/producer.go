package receiver

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/confluentinc/confluent-kafka-go/v2/kafka"
	"github.com/mdoroguncev/toll-calculator/internal/types"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

type DataProducer interface {
	ProduceData(types.OBUData) error
	Close()
}

type KafkaProducer struct {
	producer *kafka.Producer
	topic    string
}

var (
	kafkaDeliveredCount = promauto.NewCounter(prometheus.CounterOpts{
		Name: "receiver_kafka_delivered_total",
	})
	kafkaDeliveredErrorCount = promauto.NewCounter(prometheus.CounterOpts{
		Name: "receiver_kafka_delivery_errors_total",
	})
)

func NewKafkaProducer(brokers, topic string) (DataProducer, error) {
	p, err := kafka.NewProducer(&kafka.ConfigMap{"bootstrap.servers": brokers})
	if err != nil {
		return nil, err
	}
	// strat another goroutine to check if we have delivered the data.
	go func() {
		for e := range p.Events() {
			switch ev := e.(type) {
			case *kafka.Message:
				if ev.TopicPartition.Error != nil {
					kafkaDeliveredErrorCount.Inc()
					fmt.Printf("Delivery failed: %v\n", ev.TopicPartition)
				} else {
					kafkaDeliveredCount.Inc()
				}
			}
		}
	}()
	return &KafkaProducer{
		producer: p,
		topic:    topic,
	}, nil
}

func (p *KafkaProducer) ProduceData(data types.OBUData) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return p.producer.Produce(&kafka.Message{
		TopicPartition: kafka.TopicPartition{
			Topic:     &p.topic,
			Partition: kafka.PartitionAny,
		},
		Key:   []byte(strconv.Itoa(data.OBUID)),
		Value: b,
	}, nil)
}

func (p *KafkaProducer) Close() {
	msgCount := p.producer.Flush(5000)
	if msgCount > 0 {
		slog.Warn("unsended messages count", "msgCount", msgCount)
	}

	p.producer.Close()
}
