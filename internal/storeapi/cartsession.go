package storeapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/quockhanhcao/simple_store/internal/cart"
	"github.com/quockhanhcao/simple_store/internal/httpx"
)

func NewSessionManager(store scs.Store) *scs.SessionManager {
	sm := scs.New()
	if store != nil {
		sm.Store = store
	}
	sm.IdleTimeout = 30 * time.Minute
	sm.Lifetime = 24 * time.Hour
	sm.Cookie.Name = "session"
	sm.Cookie.HttpOnly = true
	sm.Cookie.SameSite = http.SameSiteLaxMode
	sm.Cookie.Persist = false
	sm.Cookie.Secure = false
	return sm
}

const cartKey = "shopping_cart"

type sessionCartItem struct {
	ProductID   int32       `json:"ProductId"`
	ProductName string      `json:"ProductName"`
	UnitPrice   httpx.Money `json:"UnitPrice"`
	Quantity    int32       `json:"Quantity"`
	ImageURL    string      `json:"ImageUrl"`
	TotalPrice  httpx.Money `json:"TotalPrice"`
}

func loadCart(ctx context.Context, sm *scs.SessionManager) (cart.Cart, error) {
	raw := sm.GetString(ctx, cartKey)
	if raw == "" {
		return cart.Cart{}, nil
	}
	var stored []sessionCartItem
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return cart.Cart{}, fmt.Errorf("decode session cart: %w", err)
	}
	items := make([]cart.Item, len(stored))
	for i, s := range stored {
		items[i] = cart.Item{
			ProductID:   s.ProductID,
			ProductName: s.ProductName,
			UnitPrice:   s.UnitPrice.Decimal(),
			Quantity:    s.Quantity,
			ImageURL:    s.ImageURL,
		}
	}
	return cart.New(items...), nil
}

func saveCart(ctx context.Context, sm *scs.SessionManager, c cart.Cart) error {
	items := c.Items()
	stored := make([]sessionCartItem, len(items))
	for i, it := range items {
		stored[i] = sessionCartItem{
			ProductID:   it.ProductID,
			ProductName: it.ProductName,
			UnitPrice:   httpx.Money(it.UnitPrice),
			Quantity:    it.Quantity,
			ImageURL:    it.ImageURL,
			TotalPrice:  httpx.Money(it.TotalPrice()),
		}
	}
	b, err := json.Marshal(stored)
	if err != nil {
		return fmt.Errorf("encode session cart: %w", err)
	}
	sm.Put(ctx, cartKey, string(b))
	return nil
}
