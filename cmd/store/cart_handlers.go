package main

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/quockhanhcao/simple_store/internal/cart"
	"github.com/shopspring/decimal"
)

type cartService interface {
	Get(ctx context.Context) (cart.Cart, error)
	Add(ctx context.Context, productID, quantity int32) error
	Update(ctx context.Context, productID, quantity int32) error
	Remove(ctx context.Context, productID int32) error
}

type cartItemResponse struct {
	ProductID   int32           `json:"productId"`
	ProductName string          `json:"productName"`
	UnitPrice   decimal.Decimal `json:"unitPrice"`
	Quantity    int32           `json:"quantity"`
	ImageURL    string          `json:"imageUrl"`
	TotalPrice  decimal.Decimal `json:"totalPrice"`
}

type cartResponse struct {
	Items []cartItemResponse `json:"items"`
	Count int32              `json:"count"`
	Total decimal.Decimal    `json:"total"`
}

func toCartResponse(c cart.Cart) cartResponse {

}

func handleGetCart(logger *slog.Logger, svc cartService) http.Handler {

}
