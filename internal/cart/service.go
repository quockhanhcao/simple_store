package cart

import (
	"context"
	"errors"
	"fmt"

	"github.com/quockhanhcao/simple_store/internal/catalog"
)

type ProductLookup interface {
	GetProduct(ctx context.Context, id int32) (catalog.Product, error)
}

type Service struct {
	products ProductLookup
}

func NewService(products ProductLookup) *Service {
	return &Service{products: products}
}

func (s *Service) Add(ctx context.Context, c Cart, productID, quantity int32) (Cart, error) {
	if c.Has(productID) {
		return c.Add(Item{ProductID: productID, Quantity: quantity}), nil
	}
	p, err := s.products.GetProduct(ctx, productID)
	if errors.Is(err, catalog.ErrProductNotFound) {
		return New(c.items...), nil
	}
	if err != nil {
		return Cart{}, fmt.Errorf("add product %d to cart: %w", productID, err)
	}
	return c.Add(Item{
		ProductID:   p.ID,
		ProductName: p.Name,
		UnitPrice:   p.Price,
		Quantity:    quantity,
		ImageURL:    p.ImageURL,
	}), nil
}
