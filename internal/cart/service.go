package cart

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/quockhanhcao/simple_store/internal/catalog"
)

type sessionStore interface {
	GetBytes(ctx context.Context, key string) []byte
	Put(ctx context.Context, key string, val any)
}

type productFinder interface {
	GetProduct(ctx context.Context, productID int32) (catalog.Product, error)
}

// this service store the sessions, and the product finder
type Service struct {
	sessions sessionStore
	products productFinder
}

func NewService(sessions sessionStore, products productFinder) *Service {
	return &Service{sessions: sessions, products: products}
}

func (s *Service) Get(ctx context.Context) (Cart, error) {
	return s.load(ctx)
}

const sessionKey = "shopping_cart"

func (s *Service) load(ctx context.Context) (Cart, error) {
	b := s.sessions.GetBytes(ctx, sessionKey)
	if b == nil {
		return Cart{}, nil
	}
	var items []Item
	if err := json.Unmarshal(b, &items); err != nil {
		return Cart{}, fmt.Errorf("decode cart from session: %w", err)
	}
	return Cart{Items: items}, nil
}

func (s *Service) save(ctx context.Context, c Cart) error {
	items := c.Items
	if items == nil {
		items = []Item{}
	}
	b, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("encode cart: %w", err)
	}
	s.sessions.Put(ctx, sessionKey, b)
	return nil
}
