package calculator

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/mdoroguncev/toll-calculator/internal/aggregator/client"
	"github.com/mdoroguncev/toll-calculator/internal/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type PositionReader interface {
	GetLastPosition(ctx context.Context, obuID int) (*types.Position, error)
}

type Service interface {
	CalculateDistance(context.Context, types.OBUData, string) (float64, error)
}

type Point struct {
	Lat  float64
	Long float64
}

type service struct {
	prevPoint      map[int]Point
	positionReader PositionReader
}

func NewService(positionReader PositionReader) Service {
	return &service{
		prevPoint:      make(map[int]Point),
		positionReader: positionReader,
	}
}

func (s *service) CalculateDistance(ctx context.Context, data types.OBUData, eventID string) (float64, error) {
	cur := Point{Lat: data.Lat, Long: data.Long}
	prev, ok := s.prevPoint[data.OBUID]

	if !ok {
		saved, err := s.readLastPosition(ctx, data.OBUID)
		if errors.Is(err, client.ErrNotFound) {
			s.prevPoint[data.OBUID] = cur
			return 0, nil
		}
		if err != nil {
			return 0, err
		}

		if eventID != "" && saved.EventID == eventID {
			s.prevPoint[data.OBUID] = Point{Lat: saved.Latitude, Long: saved.Longitude}
			return 0, nil
		}

		prev = Point{Lat: saved.Latitude, Long: saved.Longitude}
		s.prevPoint[data.OBUID] = cur
		return DistanceKm(prev, cur), nil
	}

	s.prevPoint[data.OBUID] = cur
	return DistanceKm(prev, cur), nil
}

func DistanceKm(a, b Point) float64 {
	const earthRadiusKm = 6371.0

	// Переводим градусы в радианы
	lat1 := a.Lat * math.Pi / 180
	lat2 := b.Lat * math.Pi / 180
	dLat := (b.Lat - a.Lat) * math.Pi / 180
	dLon := (b.Long - a.Long) * math.Pi / 180

	// Формула гаверсинуса
	sinLat := math.Sin(dLat / 2)
	sinLon := math.Sin(dLon / 2)

	h := sinLat*sinLat + math.Cos(lat1)*math.Cos(lat2)*sinLon*sinLon

	// Угол между точками из центра Земли (в радианах)
	c := 2 * math.Asin(math.Sqrt(h))

	// Умножаем на радиус Земли — получаем расстояние в км
	return earthRadiusKm * c
}

func (s *service) readLastPosition(ctx context.Context, obuID int) (*types.Position, error) {
	const maxAttempts = 3

	for attempt := 1; ; attempt++ {
		ctxTimeout, cancel := context.WithTimeout(ctx, time.Second*2)
		pos, err := s.positionReader.GetLastPosition(ctxTimeout, obuID)
		cancel()

		if err == nil || attempt == maxAttempts {
			return pos, err
		}

		switch status.Code(err) {
		case codes.Unavailable, codes.DeadlineExceeded:
		default:
			return nil, err
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}
