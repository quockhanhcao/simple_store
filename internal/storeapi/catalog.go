package storeapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/quockhanhcao/simple_store/internal/catalog"
	"github.com/quockhanhcao/simple_store/internal/httpx"
)

// catalogService is what the handlers need, declared by the consumer.
// *catalog.Service satisfies it; tests pass a fake.
type catalogService interface {
	ListCategories(ctx context.Context) ([]catalog.Category, error)
	ListProducts(ctx context.Context, f catalog.Filter) ([]catalog.Product, error)
	GetProduct(ctx context.Context, id int32) (catalog.Product, error)
}

type catalogHandler struct {
	svc catalogService
}

func (h *catalogHandler) register(g *gin.RouterGroup) {
	g.GET("/categories", h.listCategories)
	g.GET("/products", h.listProducts)
	g.GET("/products/:id", h.getProduct)
}

type listProductsQuery struct {
	CategoryID *int32 `form:"categoryId"`
	Search     string `form:"search"`
}

type productURI struct {
	ID int32 `uri:"id"`
}

func (h *catalogHandler) listCategories(c *gin.Context) {
	cats, err := h.svc.ListCategories(c.Request.Context())
	if err != nil {
		httpx.Abort(c, err)
		return
	}
	c.JSON(http.StatusOK, toCategoryDTOs(cats))
}

func (h *catalogHandler) listProducts(c *gin.Context) {
	var q listProductsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		httpx.Abort(c, err)
		return
	}
	if strings.TrimSpace(c.Query("categoryId")) == "" {
		q.CategoryID = nil
	}
	products, err := h.svc.ListProducts(c.Request.Context(), catalog.Filter{CategoryID: q.CategoryID, Search: q.Search})
	if err != nil {
		httpx.Abort(c, err)
		return
	}
	c.JSON(http.StatusOK, toProductDTOs(products))
}

func (h *catalogHandler) getProduct(c *gin.Context) {
	var u productURI
	if err := httpx.BindURI(c, &u); err != nil {
		httpx.Abort(c, err)
		return
	}
	p, err := h.svc.GetProduct(c.Request.Context(), u.ID)
	if err != nil {
		httpx.Abort(c, err) // ErrProductNotFound → 404 in mapError
		return
	}
	c.JSON(http.StatusOK, toProductDTO(p))
}
