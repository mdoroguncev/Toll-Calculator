package aggregator

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mdoroguncev/toll-calculator/internal/types"
)

type PostgresStore struct {
	pool *pgxpool.Pool
}

var _ Store = (*PostgresStore)(nil)

func NewPostgresStore(ctx context.Context, dsn string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &PostgresStore{
		pool: pool,
	}, nil
}

func (s *PostgresStore) Insert(ctx context.Context, dist types.Distance) error {
	query := "INSERT INTO distance (obu_id, value, unix, event_id, latitude, longitude) VALUES ($1,$2,$3,NULLIF($4, ''),$5,$6)  ON CONFLICT (event_id) DO NOTHING"

	if _, err := s.pool.Exec(ctx, query, dist.OBUID, dist.Value, dist.Unix, dist.EventID, dist.Latitude, dist.Longitude); err != nil {
		return fmt.Errorf("insert distance error %w", err)
	}

	return nil
}

func (s *PostgresStore) Get(ctx context.Context, id int) (float64, error) {
	var total float64
	var count int64
	query := "SELECT COALESCE(SUM(value), 0), COUNT(*) FROM distance WHERE obu_id = $1"

	if err := s.pool.QueryRow(ctx, query, id).Scan(&total, &count); err != nil {
		return 0, fmt.Errorf("get distance error %w", err)
	}
	if count == 0 {
		return 0, fmt.Errorf("obu %d: %w", id, ErrNotFound)
	}

	return total, nil
}

func (s *PostgresStore) Close() {
	s.pool.Close()
}

func (s *PostgresStore) GetLastPosition(ctx context.Context, obuID int) (*types.Position, error) {
	var pos types.Position
	var eventID pgtype.Text

	query := "SELECT latitude, longitude, event_id FROM distance WHERE obu_id = $1 AND latitude IS NOT NULL AND longitude IS NOT NULL ORDER BY id DESC LIMIT 1"

	err := s.pool.QueryRow(ctx, query, obuID).Scan(&pos.Latitude, &pos.Longitude, &eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("obuID %d: %w", obuID, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("get last position error: %w", err)
	}

	if eventID.Valid {
		pos.EventID = eventID.String
	}

	return &pos, nil
}
