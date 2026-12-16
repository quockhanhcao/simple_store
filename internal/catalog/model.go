// Package catalog is the storefront's read side of the product catalog (C# CatalogService).
package catalog

import "github.com/shopspring/decimal"

// Category is a product category. No JSON tags: services don't know about the wire format.
type Category struct {
	ID          int32
	Name        string
	Description string
}

// CategoryRef is the part of a category a product carries with it.
type CategoryRef struct {
	ID   int32
	Name string
}

// Product is a product together with its category (C# Include(p => p.Category)).
type Product struct {
	ID          int32
	Name        string
	Description string
	Price       decimal.Decimal
	Stock       int32
	ImageURL    string
	CategoryID  int32
	Category    CategoryRef
}

// Filter narrows ListProducts. The zero value lists everything.
type Filter struct {
	CategoryID *int32 // nil: any category
	Search     string // a literal, case-sensitive substring of name or description; blank: no filter
}
