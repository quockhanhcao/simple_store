package cart

import (
	"slices"

	"github.com/shopspring/decimal"
)

type Item struct {
	ProductID   int32
	ProductName string
	UnitPrice   decimal.Decimal
	Quantity    int32
	ImageURL    string
}

func (i Item) TotalPrice() decimal.Decimal {
	return i.UnitPrice.Mul(decimal.NewFromInt32(i.Quantity))
}

type Cart struct {
	items []Item
}

func New(items ...Item) Cart {
	return Cart{items: slices.Clone(items)}
}

func (c Cart) Items() []Item {
	if c.items == nil {
		return []Item{}
	}
	return slices.Clone(c.items)
}

func (c Cart) Has(productID int32) bool {
	return c.index(productID) >= 0
}

func (c Cart) Add(item Item) Cart {
	items := slices.Clone(c.items)
	if i := c.index(item.ProductID); i >= 0 {
		items[i].Quantity += item.Quantity
		return Cart{items: items}
	}
	return Cart{items: append(items, item)}
}

func (c Cart) Update(productID, quantity int32) Cart {
	i := c.index(productID)
	switch {
	case i < 0:
		return New(c.items...)
	case quantity <= 0:
		return c.Remove(productID)
	}
	items := slices.Clone(c.items)
	items[i].Quantity = quantity
	return Cart{items: items}
}

func (c Cart) Remove(productID int32) Cart {
	items := slices.DeleteFunc(slices.Clone(c.items), func(it Item) bool { return it.ProductID == productID })
	return Cart{items: items}
}

func (c Cart) Count() int64 {
	var n int64
	for _, it := range c.items {
		n += int64(it.Quantity)
	}
	return n
}

func (c Cart) Total() decimal.Decimal {
	total := decimal.Zero
	for _, it := range c.items {
		total = total.Add(it.TotalPrice())
	}
	return total
}

func (c Cart) index(productID int32) int {
	return slices.IndexFunc(c.items, func(it Item) bool { return it.ProductID == productID })
}
