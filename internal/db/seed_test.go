package db

import (
	"testing"

	"github.com/shopspring/decimal"
)

// The seed tables are plain data, so a typo would only show at startup. Check them here.
func TestSeedData(t *testing.T) {
	if len(seedCategories) != 4 || len(seedProducts) != 10 {
		t.Fatalf("got %d categories / %d products, want 4 / 10", len(seedCategories), len(seedProducts))
	}
	categories := map[string]bool{}
	for _, c := range seedCategories {
		if categories[c.name] {
			t.Errorf("duplicate category %q", c.name)
		}
		categories[c.name] = true
	}
	names := map[string]bool{}
	for _, p := range seedProducts {
		if names[p.name] {
			t.Errorf("duplicate product %q", p.name)
		}
		names[p.name] = true
		if !categories[p.category] {
			t.Errorf("product %q: unknown category %q", p.name, p.category)
		}
		price, err := decimal.NewFromString(p.price)
		if err != nil || !price.IsPositive() || price.Exponent() < -2 {
			t.Errorf("product %q: bad price %q", p.name, p.price)
		}
		if p.stock <= 0 {
			t.Errorf("product %q: stock %d", p.name, p.stock)
		}
	}
}
