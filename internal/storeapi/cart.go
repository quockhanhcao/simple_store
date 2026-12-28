package storeapi

import (
	"context"
	"net/http"

	"github.com/alexedwards/scs/v2"
	"github.com/gin-gonic/gin"
	"github.com/quockhanhcao/simple_store/internal/cart"
	"github.com/quockhanhcao/simple_store/internal/httpx"
)

type cartService interface {
	Add(ctx context.Context, c cart.Cart, productID, quantity int32) (cart.Cart, error)
}

type cartHandler struct {
	svc      cartService
	sessions *scs.SessionManager
}

func (h *cartHandler) register(g *gin.RouterGroup) {
	g.GET("/cart", h.get)
	g.POST("/cart/items", h.addItem)
	g.PUT("/cart/items/:productId", h.updateItem)
	g.DELETE("/cart/items/:productId", h.removeItem)
}

type addItemRequest struct {
	ProductID int32  `json:"productId"`
	Quantity  *int32 `json:"quantity"`
}

type updateItemRequest struct {
	Quantity int32 `json:"quantity"`
}

type cartItemURI struct {
	ProductID int32 `uri:"productId"`
}

type messageDTO struct {
	Message string `json:"message"`
}

func (h *cartHandler) get(c *gin.Context) {
	ct, err := loadCart(c.Request.Context(), h.sessions)
	if err != nil {
		httpx.Abort(c, err)
		return
	}
	c.JSON(http.StatusOK, toCartDTO(ct))
}

func (h *cartHandler) addItem(c *gin.Context) {
	var req addItemRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		httpx.Abort(c, err)
		return
	}
	quantity := int32(1)
	if req.Quantity != nil {
		quantity = *req.Quantity
	}
	ctx := c.Request.Context()
	ct, err := loadCart(ctx, h.sessions)
	if err != nil {
		httpx.Abort(c, err)
		return
	}
	if ct, err = h.svc.Add(ctx, ct, req.ProductID, quantity); err != nil {
		httpx.Abort(c, err)
		return
	}
	if err := saveCart(ctx, h.sessions, ct); err != nil {
		httpx.Abort(c, err)
		return
	}
	c.JSON(http.StatusOK, messageDTO{Message: "Item added to cart!"})
}

func (h *cartHandler) updateItem(c *gin.Context) {
	var u cartItemURI
	if err := httpx.BindURI(c, &u); err != nil {
		httpx.Abort(c, err)
		return
	}
	var req updateItemRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		httpx.Abort(c, err)
		return
	}
	h.change(c, func(ct cart.Cart) cart.Cart { return ct.Update(u.ProductID, req.Quantity) })
}

func (h *cartHandler) removeItem(c *gin.Context) {
	var u cartItemURI
	if err := httpx.BindURI(c, &u); err != nil {
		httpx.Abort(c, err)
		return
	}
	h.change(c, func(ct cart.Cart) cart.Cart { return ct.Remove(u.ProductID) })
}

func (h *cartHandler) change(c *gin.Context, fn func(cart.Cart) cart.Cart) {
	ctx := c.Request.Context()
	ct, err := loadCart(ctx, h.sessions)
	if err != nil {
		httpx.Abort(c, err)
		return
	}
	ct = fn(ct)
	if err := saveCart(ctx, h.sessions, ct); err != nil {
		httpx.Abort(c, err)
		return
	}
	c.JSON(http.StatusOK, toCartDTO(ct))
}
