package calculator

import (
	"context"
	"math"
	"testing"

	"github.com/mdoroguncev/toll-calculator/internal/aggregator/client"
	"github.com/mdoroguncev/toll-calculator/internal/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakePositionReader struct {
	position *types.Position
	err      error
	firstErr error
	calls    int
}

func (f *fakePositionReader) GetLastPosition(_ context.Context, _ int) (*types.Position, error) {
	f.calls++
	if f.calls == 1 && f.firstErr != nil {
		return nil, f.firstErr
	}
	return f.position, f.err
}

func TestHaversine(t *testing.T) {
	tests := []struct {
		name string
		a, b Point
		want float64
	}{
		{name: "one degree of longitude on equator", a: Point{0, 0}, b: Point{0, 1}, want: 111.19},
		{name: "Moscow to SPB", a: Point{Lat: 55.7558, Long: 37.6173}, b: Point{Lat: 59.9343, Long: 30.3351}, want: 633.0},
		{name: "The same point", a: Point{Lat: 55.7558, Long: 37.6173}, b: Point{Lat: 55.7558, Long: 37.6173}, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DistanceKm(tt.a, tt.b)
			if math.Abs(got-tt.want) > 0.5 {
				t.Errorf("DistanceKm(%v, %v) = %.2f km, want %.2f km", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestCalculateDistance_MultipleOBUs(t *testing.T) {
	svc := NewService(&fakePositionReader{err: client.ErrNotFound})

	got, err := svc.CalculateDistance(t.Context(), types.OBUData{OBUID: 1, Lat: 0, Long: 0}, "obuData:0:1")
	if err != nil {
		t.Fatalf("OBU 1, step 1: %v", err)
	}
	if got != 0 {
		t.Fatalf("OBU 1, step 1: want 0, got %v", got)
	}

	got, err = svc.CalculateDistance(t.Context(), types.OBUData{OBUID: 2, Lat: 50, Long: 50}, "obuData:0:2")
	if err != nil {
		t.Fatalf("OBU 2, step 1: %v", err)
	}
	if got != 0 {
		t.Fatalf("OBU 2, step 1: want 0, got %v", got)
	}

	got, err = svc.CalculateDistance(t.Context(), types.OBUData{OBUID: 1, Lat: 0, Long: 1}, "obuData:0:3")
	if err != nil {
		t.Fatalf("OBU 1, step 2: %v", err)
	}
	if math.Abs(got-111.19) > 0.1 {
		t.Errorf("OBU 1, step 2: want ~111.19 km, got %v km", got)
	}
}

func TestCalculateDistance_RestoresLastPosition(t *testing.T) {
	reader := &fakePositionReader{
		position: &types.Position{Latitude: 0, Longitude: 0, EventID: "obuData:0:10"},
	}
	svc := NewService(reader)

	got, err := svc.CalculateDistance(
		t.Context(),
		types.OBUData{OBUID: 42, Lat: 0, Long: 1},
		"obuData:0:11",
	)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got-111.19) > 0.1 {
		t.Fatalf("want about 111.19 km, got %v", got)
	}
	if reader.calls != 1 {
		t.Fatalf("want one position lookup, got %d", reader.calls)
	}
}

func TestCalculateDistance_RetriesUnavailablePositionLookup(t *testing.T) {
	reader := &fakePositionReader{
		firstErr: status.Error(codes.Unavailable, "aggregator starting"),
		position: &types.Position{Latitude: 0, Longitude: 0, EventID: "obuData:0:10"},
	}
	svc := NewService(reader)

	got, err := svc.CalculateDistance(
		t.Context(),
		types.OBUData{OBUID: 42, Lat: 0, Long: 1},
		"obuData:0:11",
	)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got-111.19) > 0.1 {
		t.Errorf("want about 111.19 km, got %v", got)
	}
	if reader.calls != 2 {
		t.Errorf("want two position lookups, got %d", reader.calls)
	}
}
