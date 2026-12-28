package cart

import (
	"math"
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

var (
	laptop = Item{ProductID: 1, ProductName: "Laptop Pro 15", UnitPrice: d("1299.99"), Quantity: 1, ImageURL: "/images/products/laptop.jpg"}
	book   = Item{ProductID: 7, ProductName: "ASP.NET Core in Action", UnitPrice: d("45.00"), Quantity: 2, ImageURL: "/images/products/aspnet-book.jpg"}
)

// quantities returns productID → quantity, in cart order.
func quantities(c Cart) [][2]int32 {
	out := [][2]int32{}
	for _, it := range c.Items() {
		out = append(out, [2]int32{it.ProductID, it.Quantity})
	}
	return out
}

func equal(a, b [][2]int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestZeroValueIsEmpty(t *testing.T) {
	var c Cart
	if items := c.Items(); items == nil || len(items) != 0 {
		t.Errorf("Items = %#v, want an empty non-nil slice", items)
	}
	if c.Count() != 0 || !c.Total().IsZero() || c.Has(1) {
		t.Errorf("zero cart: count %d, total %s, has(1) %v", c.Count(), c.Total(), c.Has(1))
	}
}

func TestAdd(t *testing.T) {
	tests := []struct {
		name  string
		start []Item
		add   Item
		want  [][2]int32
	}{
		{"to an empty cart", nil, laptop, [][2]int32{{1, 1}}},
		{"a new product goes last", []Item{laptop}, book, [][2]int32{{1, 1}, {7, 2}}},
		{"an existing product adds to its quantity", []Item{laptop, book}, Item{ProductID: 7, Quantity: 3}, [][2]int32{{1, 1}, {7, 5}}},
		{"zero is added as given", nil, Item{ProductID: 9, Quantity: 0}, [][2]int32{{9, 0}}},
		{"a negative quantity is not checked", []Item{book}, Item{ProductID: 7, Quantity: -5}, [][2]int32{{7, -3}}},
		{"overflow wraps like C# unchecked +=", []Item{{ProductID: 1, Quantity: math.MaxInt32}}, Item{ProductID: 1, Quantity: 1}, [][2]int32{{1, math.MinInt32}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := quantities(New(tt.start...).Add(tt.add)); !equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// Adding to an existing line keeps the line's name and price: the price is the one from the first add.
func TestAddKeepsTheFirstPrice(t *testing.T) {
	c := New(laptop).Add(Item{ProductID: 1, ProductName: "renamed", UnitPrice: d("1.00"), Quantity: 1})
	it := c.Items()[0]
	if it.ProductName != "Laptop Pro 15" || !it.UnitPrice.Equal(d("1299.99")) || it.Quantity != 2 {
		t.Errorf("got %+v", it)
	}
}

func TestUpdate(t *testing.T) {
	tests := []struct {
		name         string
		id, quantity int32
		want         [][2]int32
	}{
		{"sets the quantity", 7, 10, [][2]int32{{1, 1}, {7, 10}}},
		{"zero removes", 7, 0, [][2]int32{{1, 1}}},
		{"negative removes", 1, -1, [][2]int32{{7, 2}}},
		{"unknown product is a no-op", 99, 5, [][2]int32{{1, 1}, {7, 2}}},
		{"unknown product with zero is a no-op", 99, 0, [][2]int32{{1, 1}, {7, 2}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := quantities(New(laptop, book).Update(tt.id, tt.quantity)); !equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRemove(t *testing.T) {
	c := New(laptop, book)
	if got := quantities(c.Remove(1)); !equal(got, [][2]int32{{7, 2}}) {
		t.Errorf("remove 1: got %v", got)
	}
	if got := quantities(c.Remove(99)); !equal(got, [][2]int32{{1, 1}, {7, 2}}) {
		t.Errorf("remove unknown: got %v", got)
	}
	if got := quantities(New(laptop).Remove(1)); len(got) != 0 {
		t.Errorf("remove last: got %v", got)
	}
}

func TestCountAndTotal(t *testing.T) {
	c := New(laptop, book) // 1 × 1299.99 + 2 × 45.00
	if c.Count() != 3 {
		t.Errorf("Count = %d, want 3 (the sum of quantities, not the number of lines)", c.Count())
	}
	if want := d("1389.99"); !c.Total().Equal(want) {
		t.Errorf("Total = %s, want %s", c.Total(), want)
	}
	if want := d("90"); !book.TotalPrice().Equal(want) {
		t.Errorf("TotalPrice = %s, want %s", book.TotalPrice(), want)
	}
	// Decimal, not float: 3 × 0.10 is exactly 0.30.
	if got := (Item{UnitPrice: d("0.10"), Quantity: 3}).TotalPrice(); !got.Equal(d("0.30")) {
		t.Errorf("3 × 0.10 = %s", got)
	}
	big := New(Item{ProductID: 1, Quantity: math.MaxInt32}, Item{ProductID: 2, Quantity: math.MaxInt32})
	if big.Count() != 2*math.MaxInt32 {
		t.Errorf("Count overflowed: %d", big.Count())
	}
}

// Value semantics: no operation changes the receiver or shares memory with it.
func TestValueSemantics(t *testing.T) {
	orig := New(laptop, book)
	before := quantities(orig)
	ops := map[string]func(Cart) Cart{
		"Add existing": func(c Cart) Cart { return c.Add(Item{ProductID: 1, Quantity: 5}) },
		"Add new":      func(c Cart) Cart { return c.Add(Item{ProductID: 3, Quantity: 1}) },
		"Update":       func(c Cart) Cart { return c.Update(7, 9) },
		"Update to 0":  func(c Cart) Cart { return c.Update(1, 0) },
		"Update miss":  func(c Cart) Cart { return c.Update(99, 1) },
		"Remove":       func(c Cart) Cart { return c.Remove(1) },
	}
	for name, op := range ops {
		next := op(orig)
		if !equal(quantities(orig), before) {
			t.Fatalf("%s changed the receiver: %v", name, quantities(orig))
		}
		// Writing through the result must not reach the original either.
		if len(next.items) > 0 {
			next.items[0].Quantity = 1000
			if !equal(quantities(orig), before) {
				t.Fatalf("%s shares its backing array with the receiver", name)
			}
		}
	}

	// New and Items copy too.
	in := []Item{laptop}
	c := New(in...)
	in[0].Quantity = 50
	out := c.Items()
	out[0].Quantity = 60
	if c.Items()[0].Quantity != 1 {
		t.Errorf("New or Items shares memory: quantity = %d", c.Items()[0].Quantity)
	}
}
