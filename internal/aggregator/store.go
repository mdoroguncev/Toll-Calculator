package aggregator

import (
	"context"
	"fmt"
	"sync"

	"github.com/mdoroguncev/toll-calculator/internal/types"
)

type MemoryStore struct {
	data      map[int]float64
	positions map[int]*types.Position
	mu        sync.RWMutex
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		data:      make(map[int]float64),
		positions: make(map[int]*types.Position),
	}
}

func (ms *MemoryStore) Insert(ctx context.Context, dist types.Distance) error {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	ms.data[dist.OBUID] += dist.Value

	if dist.Latitude != nil && dist.Longitude != nil {
		ms.positions[dist.OBUID] = &types.Position{
			Latitude:  *dist.Latitude,
			Longitude: *dist.Longitude,
			EventID:   dist.EventID,
		}
	}

	return nil
}

func (ms *MemoryStore) Get(ctx context.Context, id int) (float64, error) {
	ms.mu.RLock()
	defer ms.mu.RUnlock()

	dist, ok := ms.data[id]
	if !ok {
		return 0.0, fmt.Errorf("obu %d: %w", id, ErrNotFound)
	}
	return dist, nil
}

func (ms *MemoryStore) GetLastPosition(ctx context.Context, obuID int) (*types.Position, error) {
	ms.mu.RLock()
	defer ms.mu.RUnlock()

	pos, ok := ms.positions[obuID]
	if !ok {
		return nil, fmt.Errorf("obu %d, %w", obuID, ErrNotFound)
	}

	snapshot := *pos
	return &snapshot, nil
}

func NewStore(ctx context.Context, storeType, dsn string) (Store, error) {
	switch storeType {
	case "memory":
		return NewMemoryStore(), nil
	case "postgres":
		s, err := NewPostgresStore(ctx, dsn)
		if err != nil {
			return nil, err
		}
		return s, nil
	default:
		return nil, fmt.Errorf("unknown store type %q", storeType)
	}
}

func (ms *MemoryStore) Close() {}
