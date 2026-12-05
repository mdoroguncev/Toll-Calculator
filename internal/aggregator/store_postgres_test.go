package aggregator

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/mdoroguncev/toll-calculator/internal/types"
)

func TestPostgresStore(t *testing.T) {
	got := os.Getenv("TEST_DB_DSN")
	if got == "" {
		t.Skip("TEST_DB_DSN not set")
	}

	store, err := NewPostgresStore(t.Context(), got)
	if err != nil {
		t.Fatalf("failed to create postgres store %v", err)
	}
	t.Cleanup(store.Close)

	testOBUIDs := []int{101, 102, 103, 104, 105, 106, 107, 108, 200, 201}

	cleanup := func(t *testing.T) {
		t.Helper()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if _, err := store.pool.Exec(ctx,
			`DELETE FROM distance WHERE obu_id = ANY($1)`, testOBUIDs); err != nil {
			t.Fatalf("failed to clean test rows: %v", err)
		}
	}
	cleanup(t)
	t.Cleanup(func() { cleanup(t) })

	tests := []struct {
		name         string
		inserts      []types.Distance
		obuID        int
		wantKm       float64
		wantCount    int
		wantErr      error
		wantLatNull  bool
		wantLongNull bool
	}{
		{
			name: "sum distances for one OBU",
			inserts: []types.Distance{
				{OBUID: 101, Value: 1.5, Unix: 1700000000},
				{OBUID: 101, Value: 2.5, Unix: 1700000000},
				{OBUID: 102, Value: 9, Unix: 1700000000},
			},
			obuID:   101,
			wantKm:  4.0,
			wantErr: nil,
		},
		{
			name: "zero distance for known OBU",
			inserts: []types.Distance{
				{OBUID: 103, Value: 0, Unix: 1700000000},
			},
			obuID:   103,
			wantKm:  0,
			wantErr: nil,
		},
		{
			name:    "unknown OBU",
			obuID:   104,
			wantErr: ErrNotFound,
		},
		{
			name: "add event twice",
			inserts: []types.Distance{
				{OBUID: 105, Value: 9, Unix: 1700000000, EventID: "123"},
				{OBUID: 105, Value: 9, Unix: 1700000000, EventID: "123"},
			},
			obuID:     105,
			wantKm:    9,
			wantCount: 1,
			wantErr:   nil,
		},
		{
			name: "with coordinates",
			inserts: []types.Distance{
				{OBUID: 106, Value: 1.5, Unix: 1700000000, Latitude: FloatPtr(0), Longitude: FloatPtr(37.61)},
			},
			obuID:        106,
			wantKm:       1.5,
			wantLatNull:  false,
			wantLongNull: false,
		},
		{
			name: "without coordinates",
			inserts: []types.Distance{
				{OBUID: 107, Value: 3.0, Unix: 1700000000},
			},
			obuID:        107,
			wantKm:       3.0,
			wantLatNull:  true,
			wantLongNull: true,
		},
	}

	for _, tt := range tests {
		ctx := t.Context()
		t.Run(tt.name, func(t *testing.T) {
			for _, dist := range tt.inserts {
				if err := store.Insert(ctx, dist); err != nil {
					t.Fatalf("failed to insert distance %v", err)
				}
			}

			gotKm, err := store.Get(ctx, tt.obuID)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("want error %v, got %v", tt.wantErr, err)
			}

			if tt.wantErr == nil && gotKm != tt.wantKm {
				t.Errorf("want km %v, got %v", tt.wantKm, gotKm)
			}

			if tt.wantCount > 0 {
				var count int
				err := store.pool.QueryRow(ctx, "SELECT COUNT(*) FROM distance WHERE obu_id = $1", tt.obuID).Scan(&count)
				if err != nil {
					t.Fatalf("failed to count rows %v", err)
				}
				if count != tt.wantCount {
					t.Errorf("want %d rows, got %d", tt.wantCount, count)
				}
			}

			if tt.wantLatNull || tt.wantLongNull || tt.obuID == 106 {
				var lat, long *float64

				query := "SELECT latitude, longitude FROM distance WHERE obu_id = $1"
				if err := store.pool.QueryRow(ctx, query, tt.obuID).Scan(&lat, &long); err != nil {
					t.Fatalf("failed to select coordinates, %v", err)
				}

				if tt.wantLatNull && lat != nil {
					t.Errorf("want NULL latitude, got %v", *lat)
				}
				if !tt.wantLatNull && (lat == nil || *lat != 0) {
					t.Errorf("want latitude = 0, got %v", lat)
				}

				if tt.wantLongNull && long != nil {
					t.Errorf("want NULL longitude, got %v", *long)
				}
				if !tt.wantLongNull && (long == nil || *long != 37.61) {
					t.Errorf("want latitude = 37.61, got %v", long)
				}
			}
		})
	}

	t.Run("store Unix timestamp", func(t *testing.T) {
		ctx := t.Context()

		dist := types.Distance{
			OBUID: 108,
			Value: 1.5,
			Unix:  1700000000,
		}

		if err := store.Insert(ctx, dist); err != nil {
			t.Fatalf("failed to insert distance %v", err)
		}

		var gotUnix int64
		query := "SELECT unix FROM distance WHERE obu_id = $1"
		if err := store.pool.QueryRow(ctx, query, dist.OBUID).Scan(&gotUnix); err != nil {
			t.Fatalf("failed to read unix timestamp: %v", err)
		}

		if gotUnix != int64(dist.Unix) {
			t.Errorf("want unix %d, got %d", dist.Unix, gotUnix)
		}
	})

	t.Run("get last position return newest", func(t *testing.T) {
		ctx := t.Context()
		obuID := 200

		if err := store.Insert(ctx, types.Distance{
			OBUID: obuID, Value: 1.0, Unix: 1700000005, EventID: "old",
			Latitude: FloatPtr(30.0), Longitude: FloatPtr(40.0),
		}); err != nil {
			t.Fatalf("old insert error %v", err)
		}

		if err = store.Insert(ctx, types.Distance{
			OBUID: obuID, Value: 1.0, Unix: 1700000005, EventID: "new",
			Latitude: FloatPtr(30.0), Longitude: FloatPtr(40.0),
		}); err != nil {
			t.Fatalf("new insert error %v", err)
		}

		pos, err := store.GetLastPosition(ctx, obuID)
		if err != nil {
			t.Fatalf("get last position error, %v", err)
		}

		if pos.EventID != "new" {
			t.Errorf("want eventID new, got %s", pos.EventID)
		}

		if pos.Latitude != 30 || pos.Longitude != 40 {
			t.Errorf("want latitude = 30, longitude = 40, got %g, %g", pos.Latitude, pos.Longitude)
		}
	})

	t.Run("get last position returns NotFound for no coords", func(t *testing.T) {
		ctx := t.Context()
		obuID := 201

		if err := store.Insert(ctx, types.Distance{
			OBUID: obuID, Value: 1.0, Unix: 1700000005, EventID: "no coordinates",
		}); err != nil {
			t.Errorf("insert error, %v", err)
		}

		_, err := store.GetLastPosition(ctx, obuID)
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("want ErrNotFound, got %v", err)
		}
	})
}

func FloatPtr(f float64) *float64 {
	return &f
}
