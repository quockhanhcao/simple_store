package cart

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/shopspring/decimal"
)

func item(id, qty int32, price string) Item {
	return Item{
		ProductID:   id,
		ProductName: "p",
		UnitPrice:   decimal.RequireFromString(price),
		Quantity:    qty,
		ImageURL:    "/images/products/p.jpg",
	}
}

// lines is a compact view of a cart for comparisons: {productID, quantity} pairs in order.
type line struct{ id, qty int32 }

func lines(c Cart) []line {
	out := make([]line, 0, len(c.Items))
	for _, it := range c.Items {
		out = append(out, line{it.ProductID, it.Quantity})
	}
	return out
}

func TestCartHas(t *testing.T) {
	t.Parallel()
	c := Cart{Items: []Item{item(1, 1, "1"), item(2, 1, "1")}}
	if !c.Has(1) || !c.Has(2) {
		t.Errorf("Has: want true for products 1 and 2")
	}
	if c.Has(3) {
		t.Errorf("Has(3): want false")
	}
	var empty Cart
	if empty.Has(1) {
		t.Errorf("empty cart Has(1): want false")
	}
}

func TestCartAdd(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		start []Item
		add   Item
		want  []line
	}{
		{"new product to empty cart", nil, item(1, 2, "10"), []line{{1, 2}}},
		{"new product appended", []Item{item(1, 2, "10")}, item(2, 1, "5"), []line{{1, 2}, {2, 1}}},
		{"existing product sums quantity", []Item{item(1, 2, "10")}, item(1, 3, "10"), []line{{1, 5}}},
		{"existing product, quantity only", []Item{item(1, 2, "10"), item(2, 1, "5")}, Item{ProductID: 2, Quantity: 4}, []line{{1, 2}, {2, 5}}},
		// Quirk (backlog #4): no checks, the line can go negative and stays in the cart.
		{"negative quantity on existing", []Item{item(1, 3, "10")}, item(1, -10, "10"), []line{{1, -7}}},
		{"zero quantity on new", nil, item(1, 0, "10"), []line{{1, 0}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := Cart{Items: slices.Clone(tt.start)}
			c.Add(tt.add)
			if got := lines(c); !slices.Equal(got, tt.want) {
				t.Errorf("lines = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCartAddKeepsStoredPrice(t *testing.T) {
	t.Parallel()
	// Adding an existing product only changes the quantity: the price stored on the
	// first add is kept (stale prices are faithful, backlog #2).
	c := Cart{Items: []Item{item(1, 1, "10.00")}}
	c.Add(item(1, 1, "99.00"))
	if got := c.Items[0].UnitPrice; !got.Equal(decimal.RequireFromString("10.00")) {
		t.Errorf("UnitPrice = %s, want 10.00", got)
	}
}

func TestCartUpdate(t *testing.T) {
	t.Parallel()
	three := []Item{item(1, 1, "1"), item(2, 2, "1"), item(3, 3, "1")}
	tests := []struct {
		name    string
		start   []Item
		id, qty int32
		want    []line
	}{
		{"set quantity", three, 2, 5, []line{{1, 1}, {2, 5}, {3, 3}}},
		{"zero removes (middle)", three, 2, 0, []line{{1, 1}, {3, 3}}},
		{"negative removes (first)", three, 1, -1, []line{{2, 2}, {3, 3}}},
		{"zero removes (last)", three, 3, 0, []line{{1, 1}, {2, 2}}},
		{"zero removes the only line", []Item{item(1, 1, "1")}, 1, 0, []line{}},
		{"unknown product is a no-op", three, 42, 7, []line{{1, 1}, {2, 2}, {3, 3}}},
		{"unknown product with zero is a no-op", three, 42, 0, []line{{1, 1}, {2, 2}, {3, 3}}},
		{"empty cart is a no-op", nil, 1, 3, []line{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := Cart{Items: slices.Clone(tt.start)}
			c.Update(tt.id, tt.qty)
			if got := lines(c); !slices.Equal(got, tt.want) {
				t.Errorf("lines = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCartRemove(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		start []Item
		id    int32
		want  []line
	}{
		{"removes the line", []Item{item(1, 1, "1"), item(2, 2, "1")}, 1, []line{{2, 2}}},
		{"removes the last line", []Item{item(1, 1, "1"), item(2, 2, "1")}, 2, []line{{1, 1}}},
		// C# uses RemoveAll: every line with that ID goes, even adjacent ones.
		{"removes every matching line", []Item{item(1, 1, "1"), item(1, 2, "1"), item(2, 3, "1"), item(1, 4, "1")}, 1, []line{{2, 3}}},
		{"unknown product is a no-op", []Item{item(1, 1, "1")}, 42, []line{{1, 1}}},
		{"empty cart is a no-op", nil, 1, []line{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := Cart{Items: slices.Clone(tt.start)}
			c.Remove(tt.id)
			if got := lines(c); !slices.Equal(got, tt.want) {
				t.Errorf("lines = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCartCountAndTotal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		items     []Item
		wantCount int32
		wantTotal string
	}{
		{"empty", nil, 0, "0"},
		{"one line", []Item{item(1, 3, "199.99")}, 3, "599.97"},
		{"several lines", []Item{item(1, 2, "199.99"), item(2, 1, "0.01"), item(3, 4, "12.50")}, 7, "449.99"},
		{"negative line counts negative", []Item{item(1, 5, "10"), item(2, -2, "3")}, 3, "44"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := Cart{Items: tt.items}
			if got := c.Count(); got != tt.wantCount {
				t.Errorf("Count() = %d, want %d", got, tt.wantCount)
			}
			want := decimal.RequireFromString(tt.wantTotal)
			if got := c.Total(); !got.Equal(want) { // decimal: Equal, never ==
				t.Errorf("Total() = %s, want %s", got, want)
			}
		})
	}
}

func TestItemTotalPrice(t *testing.T) {
	t.Parallel()
	got := item(1, 3, "199.99").TotalPrice()
	if want := decimal.RequireFromString("599.97"); !got.Equal(want) {
		t.Errorf("TotalPrice() = %s, want %s", got, want)
	}
}

// The session stores items as JSON with the C# CartItem property names.
// This pins the storage shape: changing a tag breaks carts already in memory.
func TestItemJSONShape(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(item(1, 2, "199.99"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	wantKeys := []string{"ImageUrl", "ProductId", "ProductName", "Quantity", "UnitPrice"}
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, wantKeys) {
		t.Errorf("JSON keys = %v, want %v", keys, wantKeys)
	}

	var back Item
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	orig := item(1, 2, "199.99")
	if back.ProductID != orig.ProductID || back.Quantity != orig.Quantity ||
		back.ProductName != orig.ProductName || back.ImageURL != orig.ImageURL ||
		!back.UnitPrice.Equal(orig.UnitPrice) {
		t.Errorf("round trip = %+v, want %+v", back, orig)
	}
}
