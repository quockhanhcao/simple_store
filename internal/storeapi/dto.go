package storeapi

import (
	"github.com/quockhanhcao/simple_store/internal/catalog"
	"github.com/quockhanhcao/simple_store/internal/httpx"
)

type categoryDTO struct {
	ID          int32  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type categoryRefDTO struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

type productDTO struct {
	ID          int32          `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Price       httpx.Money    `json:"price"`
	Stock       int32          `json:"stock"`
	ImageURL    string         `json:"imageUrl"`
	CategoryID  int32          `json:"categoryId"`
	Category    categoryRefDTO `json:"category"`
}

func toCategoryDTOs(cs []catalog.Category) []categoryDTO {
	out := make([]categoryDTO, len(cs))
	for i, c := range cs {
		out[i] = categoryDTO{ID: c.ID, Name: c.Name, Description: c.Description}
	}
	return out
}

func toProductDTO(p catalog.Product) productDTO {
	return productDTO{
		ID:          p.ID,
		Name:        p.Name,
		Description: p.Description,
		Price:       httpx.Money(p.Price),
		Stock:       p.Stock,
		ImageURL:    p.ImageURL,
		CategoryID:  p.CategoryID,
		Category:    categoryRefDTO{ID: p.Category.ID, Name: p.Category.Name},
	}
}

func toProductDTOs(ps []catalog.Product) []productDTO {
	out := make([]productDTO, len(ps))
	for i, p := range ps {
		out[i] = toProductDTO(p)
	}
	return out
}
