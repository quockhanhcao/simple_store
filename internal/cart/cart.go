package cart

import (
	"slices"

	"github.com/shopspring/decimal"
)

type Item struct {
	ProductID   int32           `json:"ProductId"`
	ProductName string          `json:"ProductName"`
	UnitPrice   decimal.Decimal `json:"UnitPrice"`
	Quantity    int32           `json:"Quantity"`
	ImageURL    string          `json:"ImageUrl"`
}

func (i Item) TotalPrice() decimal.Decimal {
	return i.UnitPrice.Mul(decimal.NewFromInt32(i.Quantity))
}

type Cart struct {
	Items []Item
}

func (c *Cart) Has(productID int32) bool {
	for _, item := range c.Items {
		if item.ProductID == productID {
			return true
		}
	}
	return false
}

func (c *Cart) Add(item Item) {
	for idx, it := range c.Items {
		if it.ProductID == item.ProductID {
			c.Items[idx].Quantity += item.Quantity
			return
		}
	}
	c.Items = append(c.Items, item)
}

func (c *Cart) Update(productID, quantity int32) {
	if !c.Has(productID) {
		return
	}
	for idx, item := range c.Items {
		if item.ProductID == productID {
			if quantity <= 0 {
				c.Items = slices.DeleteFunc(c.Items, func(it Item) bool {
					return it.ProductID == productID
				})
				return
			} else {
				c.Items[idx].Quantity = quantity
				return
			}
		}
	}
}

func (c *Cart) Remove(productID int32) {
	for _, item := range c.Items {
		if item.ProductID == productID {
			c.Items = slices.DeleteFunc(c.Items, func(it Item) bool {
				return it.ProductID == productID
			})
		}
	}
}

func (c *Cart) Count() int32 {
	var count int32
	for _, item := range c.Items {
		count += item.Quantity
	}
	return count
}

func (c *Cart) Total() decimal.Decimal {
	var total decimal.Decimal
	for _, item := range c.Items {
		total = total.Add(item.TotalPrice())
	}
	return total
}
