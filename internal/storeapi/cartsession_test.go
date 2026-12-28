package storeapi

import (
	"context"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/quockhanhcao/simple_store/internal/cart"
	"github.com/shopspring/decimal"
)

// sessionContext returns a context holding a new, empty session, as LoadAndSave would.
func sessionContext(t *testing.T) (context.Context, *scs.SessionManager) {
	t.Helper()
	sm := NewSessionManager(nil)
	ctx, err := sm.Load(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	return ctx, sm
}

func TestNewSessionManager(t *testing.T) {
	t.Parallel()
	sm := NewSessionManager(nil)
	if sm.IdleTimeout != 30*time.Minute {
		t.Errorf("IdleTimeout = %v, want 30m", sm.IdleTimeout)
	}
	if !sm.Cookie.HttpOnly || sm.Cookie.Persist {
		t.Errorf("cookie = %+v, want HttpOnly and not persistent", sm.Cookie)
	}
}

// The stored JSON is the shape C#'s System.Text.Json wrote: PascalCase, TotalPrice included.
func TestSaveCartFormat(t *testing.T) {
	t.Parallel()
	ctx, sm := sessionContext(t)
	c := cart.New(cart.Item{ProductID: 7, ProductName: "ASP.NET Core in Action", UnitPrice: decimal.NewFromInt(45),
		Quantity: 2, ImageURL: "/images/products/aspnet-book.jpg"})
	if err := saveCart(ctx, sm, c); err != nil {
		t.Fatal(err)
	}
	want := `[{"ProductId":7,"ProductName":"ASP.NET Core in Action","UnitPrice":45.00,"Quantity":2,` +
		`"ImageUrl":"/images/products/aspnet-book.jpg","TotalPrice":90.00}]`
	if got := sm.GetString(ctx, cartKey); got != want {
		t.Errorf("stored =\n%s\nwant\n%s", got, want)
	}

	if err := saveCart(ctx, sm, cart.Cart{}); err != nil {
		t.Fatal(err)
	}
	if got := sm.GetString(ctx, cartKey); got != "[]" {
		t.Errorf("empty cart stored as %s, want []", got)
	}
}

func TestLoadCart(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, stored string // "" = key not set
		wantErr      bool
		wantItems    int
	}{
		{"no key", "", false, 0},
		{"empty list", "[]", false, 0},
		{"JSON null", "null", false, 0},
		{"C# JSON, TotalPrice ignored", `[{"ProductId":1,"ProductName":"x","UnitPrice":1.50,"Quantity":2,"ImageUrl":"/i","TotalPrice":999}]`, false, 1},
		{"corrupt", `[{"ProductId":`, true, 0},
		{"wrong shape", `{"ProductId":1}`, true, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, sm := sessionContext(t)
			if tt.stored != "" {
				sm.Put(ctx, cartKey, tt.stored)
			}
			c, err := loadCart(ctx, sm)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got := len(c.Items()); got != tt.wantItems {
				t.Errorf("items = %d, want %d", got, tt.wantItems)
			}
			if tt.wantItems == 1 {
				it := c.Items()[0]
				if !it.UnitPrice.Equal(decimal.RequireFromString("1.5")) || !it.TotalPrice().Equal(decimal.NewFromInt(3)) {
					t.Errorf("item = %+v, total %s (TotalPrice must be recomputed, not read)", it, it.TotalPrice())
				}
			}
		})
	}
}

func TestCartRoundTrip(t *testing.T) {
	t.Parallel()
	ctx, sm := sessionContext(t)
	in := cart.New(
		cart.Item{ProductID: 1, ProductName: "Laptop Pro 15", UnitPrice: decimal.RequireFromString("1299.99"), Quantity: 3, ImageURL: "/a"},
		cart.Item{ProductID: 7, ProductName: "Book", UnitPrice: decimal.RequireFromString("45"), Quantity: -1, ImageURL: "/b"},
	)
	if err := saveCart(ctx, sm, in); err != nil {
		t.Fatal(err)
	}
	out, err := loadCart(ctx, sm)
	if err != nil {
		t.Fatal(err)
	}
	a, b := in.Items(), out.Items()
	if len(a) != len(b) {
		t.Fatalf("got %d items, want %d", len(b), len(a))
	}
	for i := range a {
		if !a[i].UnitPrice.Equal(b[i].UnitPrice) {
			t.Errorf("item %d price %s, want %s", i, b[i].UnitPrice, a[i].UnitPrice)
		}
		a[i].UnitPrice, b[i].UnitPrice = decimal.Zero, decimal.Zero
		if a[i] != b[i] {
			t.Errorf("item %d = %+v, want %+v", i, b[i], a[i])
		}
	}
}
