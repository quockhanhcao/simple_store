package cart

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/quockhanhcao/simple_store/internal/catalog"
)

var _ ProductLookup = (*catalog.Service)(nil) // the real catalog service fits

// fakeProducts serves products by id and counts the lookups.
type fakeProducts struct {
	products map[int32]catalog.Product
	err      error
	calls    int
}

func (f *fakeProducts) GetProduct(_ context.Context, id int32) (catalog.Product, error) {
	f.calls++
	if f.err != nil {
		return catalog.Product{}, f.err
	}
	p, ok := f.products[id]
	if !ok {
		return catalog.Product{}, catalog.ErrProductNotFound
	}
	return p, nil
}

func newFake() *fakeProducts {
	return &fakeProducts{products: map[int32]catalog.Product{
		1: {ID: 1, Name: "Laptop Pro 15", Price: d("1299.99"), ImageURL: "/images/products/laptop.jpg"},
		7: {ID: 7, Name: "ASP.NET Core in Action", Price: d("45.00"), ImageURL: "/images/products/aspnet-book.jpg"},
	}}
}

func TestServiceAddNewProduct(t *testing.T) {
	repo := newFake()
	c, err := NewService(repo).Add(context.Background(), New(laptop), 7, 3)
	if err != nil {
		t.Fatal(err)
	}
	if repo.calls != 1 {
		t.Errorf("lookups = %d, want 1", repo.calls)
	}
	items := c.Items()
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	got := items[1]
	if got.ProductID != 7 || got.ProductName != "ASP.NET Core in Action" || !got.UnitPrice.Equal(d("45")) ||
		got.Quantity != 3 || got.ImageURL != "/images/products/aspnet-book.jpg" {
		t.Errorf("new line = %+v", got)
	}
}

// An existing line only gets the quantity added: no lookup, so not even a deleted
// product or a price change is noticed (C#: existing.Quantity += quantity).
func TestServiceAddExistingSkipsLookup(t *testing.T) {
	repo := newFake()
	repo.err = errors.New("the database is down") // would fail if it were called
	c, err := NewService(repo).Add(context.Background(), New(laptop), 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	if repo.calls != 0 {
		t.Errorf("lookups = %d, want 0", repo.calls)
	}
	if it := c.Items()[0]; it.Quantity != 5 || !it.UnitPrice.Equal(d("1299.99")) {
		t.Errorf("line = %+v", it)
	}
}

func TestServiceAddMissingProduct(t *testing.T) {
	start := New(laptop)
	c, err := NewService(newFake()).Add(context.Background(), start, 999, 1)
	if err != nil {
		t.Fatalf("err = %v, want nil (a missing product is silently ignored)", err)
	}
	if got := quantities(c); !equal(got, [][2]int32{{1, 1}}) {
		t.Errorf("cart = %v, want it unchanged", got)
	}
}

func TestServiceAddQuantityNotChecked(t *testing.T) {
	for _, q := range []int32{0, -2} {
		c, err := NewService(newFake()).Add(context.Background(), Cart{}, 7, q)
		if err != nil {
			t.Fatal(err)
		}
		if got := quantities(c); !equal(got, [][2]int32{{7, q}}) {
			t.Errorf("quantity %d: cart = %v", q, got)
		}
	}
}

func TestServiceAddLookupError(t *testing.T) {
	boom := errors.New("connection refused")
	repo := newFake()
	repo.err = fmt.Errorf("get product: %w", boom)
	_, err := NewService(repo).Add(context.Background(), New(laptop), 7, 1)
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want it to wrap %v", err, boom)
	}
}
