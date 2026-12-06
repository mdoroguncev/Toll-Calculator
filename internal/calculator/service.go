package calculator

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/mdoroguncev/toll-calculator/internal/aggregator/client"
	"github.com/mdoroguncev/toll-calculator/internal/types"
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
		ctxTimeout, cancel := context.WithTimeout(ctx, time.Second*2)
		defer cancel()

		saved, err := s.positionReader.GetLastPosition(ctxTimeout, data.OBUID)
		if err != nil {
			if errors.Is(err, client.ErrNotFound) {
				s.prevPoint[data.OBUID] = cur
				return 0, nil
			}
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
