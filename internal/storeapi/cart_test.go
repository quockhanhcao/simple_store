package storeapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/quockhanhcao/simple_store/internal/cart"
	"github.com/quockhanhcao/simple_store/internal/catalog"
)

var _ cartService = (*cart.Service)(nil) // the real service fits the handler's interface

// client is a browser with a one-cookie jar: it sends back the session cookie it was given.
type client struct {
	t       *testing.T
	h       http.Handler
	session *http.Cookie
}

func newCartClient(t *testing.T, h http.Handler) *client {
	return &client{t: t, h: h}
}

func (cl *client) do(method, path, body string) *httptest.ResponseRecorder {
	cl.t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	if cl.session != nil {
		req.AddCookie(cl.session)
	}
	rec := httptest.NewRecorder()
	cl.h.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == "session" {
			cl.session = ck
		}
	}
	return rec
}

// expect checks the status and, when want is not empty, the exact body.
func (cl *client) expect(method, path, body string, wantStatus int, want string) *httptest.ResponseRecorder {
	cl.t.Helper()
	rec := cl.do(method, path, body)
	if rec.Code != wantStatus {
		cl.t.Fatalf("%s %s %s = %d %s, want %d", method, path, body, rec.Code, rec.Body, wantStatus)
	}
	if want != "" && rec.Body.String() != want {
		cl.t.Fatalf("%s %s %s body =\n%s\nwant\n%s", method, path, body, rec.Body, want)
	}
	return rec
}

const (
	added       = `{"message":"Item added to cart!"}`
	emptyCart   = `{"items":[],"count":0,"total":0.00}`
	laptopJSON  = `{"productId":1,"productName":"Laptop Pro 15","unitPrice":1299.99,"quantity":%d,"imageUrl":"/images/products/laptop.jpg","totalPrice":%s}`
	bookJSON    = `{"productId":7,"productName":"ASP.NET Core in Action","unitPrice":45.00,"quantity":%d,"imageUrl":"/images/products/aspnet-book.jpg","totalPrice":%s}`
	cartsPrefix = "/api/v1/cart"
)

func line(format string, qty int, total string) string {
	return fmt.Sprintf(format, qty, total)
}

func cartJSON(count int, total string, lines ...string) string {
	return fmt.Sprintf(`{"items":[%s],"count":%d,"total":%s}`, strings.Join(lines, ","), count, total)
}

func newCartRouter(svc *fakeCatalog) http.Handler {
	return newTestRouter("Production", Deps{Catalog: svc})
}

func TestCartFlow(t *testing.T) {
	t.Parallel()
	cl := newCartClient(t, newCartRouter(&fakeCatalog{products: []catalog.Product{laptop, book}}))

	// Reading an empty cart doesn't start a session (C# only sets the cookie once the session is written).
	cl.expect("GET", cartsPrefix, "", 200, emptyCart)
	if cl.session != nil {
		t.Fatal("GET /cart set a session cookie")
	}

	cl.expect("POST", cartsPrefix+"/items", `{"productId":1}`, 200, added) // quantity defaults to 1
	if cl.session == nil {
		t.Fatal("no session cookie after adding an item")
	}
	cl.expect("POST", cartsPrefix+"/items", `{"productId":7,"quantity":2}`, 200, added)
	cl.expect("POST", cartsPrefix+"/items", `{"productId":1,"quantity":2}`, 200, added) // adds to the line
	cl.expect("POST", cartsPrefix+"/items", `{"productId":999}`, 200, added)            // missing: still "added"

	cl.expect("GET", cartsPrefix, "", 200, cartJSON(5, "3989.97",
		line(laptopJSON, 3, "3899.97"), line(bookJSON, 2, "90.00")))

	cl.expect("PUT", cartsPrefix+"/items/7", `{"quantity":5}`, 200, cartJSON(8, "4124.97",
		line(laptopJSON, 3, "3899.97"), line(bookJSON, 5, "225.00")))
	cl.expect("PUT", cartsPrefix+"/items/42", `{"quantity":5}`, 200, cartJSON(8, "4124.97", // unknown: no-op
		line(laptopJSON, 3, "3899.97"), line(bookJSON, 5, "225.00")))
	cl.expect("PUT", cartsPrefix+"/items/7", `{"quantity":0}`, 200, cartJSON(3, "3899.97", // ≤0 removes
		line(laptopJSON, 3, "3899.97")))
	cl.expect("DELETE", cartsPrefix+"/items/42", "", 200, cartJSON(3, "3899.97", // unknown: no-op
		line(laptopJSON, 3, "3899.97")))
	cl.expect("DELETE", cartsPrefix+"/items/1", "", 200, emptyCart)
	cl.expect("GET", cartsPrefix, "", 200, emptyCart)
}

// The C# quirks the contract keeps: no quantity checks, and a missing field binds as 0.
func TestCartQuirks(t *testing.T) {
	t.Parallel()
	cl := newCartClient(t, newCartRouter(&fakeCatalog{products: []catalog.Product{laptop, book}}))

	cl.expect("POST", cartsPrefix+"/items", `{}`, 200, added) // productId 0: no such product
	cl.expect("GET", cartsPrefix, "", 200, emptyCart)

	cl.expect("POST", cartsPrefix+"/items", `{"productId":7,"quantity":0}`, 200, added) // 0 is not the default
	cl.expect("POST", cartsPrefix+"/items", `{"productId":1,"quantity":-2}`, 200, added)
	cl.expect("GET", cartsPrefix, "", 200, cartJSON(-2, "-2599.98",
		line(bookJSON, 0, "0.00"), line(laptopJSON, -2, "-2599.98")))

	cl.expect("POST", cartsPrefix+"/items", `{"productId":1,"quantity":null}`, 200, added) // null = absent = 1
	cl.expect("PUT", cartsPrefix+"/items/7", `{}`, 200, cartJSON(-1, "-1299.99",           // missing quantity = 0 = remove
		line(laptopJSON, -1, "-1299.99")))
}

func TestCartSessionCookie(t *testing.T) {
	t.Parallel()
	cl := newCartClient(t, newCartRouter(&fakeCatalog{products: []catalog.Product{laptop}}))
	rec := cl.do("POST", cartsPrefix+"/items", `{"productId":1}`)
	ck := cl.session
	if ck == nil {
		t.Fatal("no session cookie")
	}
	if !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" {
		t.Errorf("cookie = %+v, want HttpOnly, SameSite=Lax, Path=/", ck)
	}
	if ck.MaxAge != 0 || !ck.Expires.IsZero() {
		t.Errorf("cookie has MaxAge %d / Expires %v, want a browser-session cookie", ck.MaxAge, ck.Expires)
	}
	if rec.Header().Get("Vary") != "Cookie" {
		t.Errorf("Vary = %q, want Cookie", rec.Header().Get("Vary"))
	}
}

// Each browser has its own cart, and the cart lives only in this process's memory.
func TestCartIsolationAndRestart(t *testing.T) {
	t.Parallel()
	svc := &fakeCatalog{products: []catalog.Product{laptop}}
	h := newCartRouter(svc)

	alice := newCartClient(t, h)
	alice.expect("POST", cartsPrefix+"/items", `{"productId":1}`, 200, added)
	newCartClient(t, h).expect("GET", cartsPrefix, "", 200, emptyCart)

	// A new router has a new memstore: the old cookie names a session that no longer exists.
	restarted := newCartClient(t, newCartRouter(svc))
	restarted.session = alice.session
	restarted.expect("GET", cartsPrefix, "", 200, emptyCart)
	alice.expect("GET", cartsPrefix, "", 200, cartJSON(1, "1299.99", line(laptopJSON, 1, "1299.99")))
}

func TestCartBadRequests(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, method, path, body string
	}{
		{"add: empty body", "POST", "/items", ""},
		{"add: not JSON", "POST", "/items", `{productId:1}`},
		{"add: productId is a string", "POST", "/items", `{"productId":"1"}`},
		{"add: unknown field", "POST", "/items", `{"productId":1,"qty":2}`},
		{"add: quantity overflows int32", "POST", "/items", `{"productId":1,"quantity":3000000000}`},
		{"add: quantity is not an integer", "POST", "/items", `{"productId":1,"quantity":1.5}`},
		{"update: id not an int", "PUT", "/items/abc", `{"quantity":1}`},
		{"update: id overflows", "PUT", "/items/99999999999", `{"quantity":1}`},
		{"update: empty body", "PUT", "/items/1", ""},
		{"remove: id not an int", "DELETE", "/items/abc", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cl := newCartClient(t, newCartRouter(&fakeCatalog{products: []catalog.Product{laptop}}))
			rec := cl.expect(tt.method, cartsPrefix+tt.path, tt.body, 400, "")
			if code := errorCode(t, rec); code != "bad_request" {
				t.Errorf("code = %q, want bad_request", code)
			}
			if cl.session != nil {
				t.Error("a rejected request started a session")
			}
		})
	}
}

// A failing product lookup is a 500 that leaks nothing and leaves the cart as it was.
func TestCartLookupError(t *testing.T) {
	t.Parallel()
	svc := &fakeCatalog{products: []catalog.Product{laptop, book}}
	cl := newCartClient(t, newCartRouter(svc))
	cl.expect("POST", cartsPrefix+"/items", `{"productId":1}`, 200, added)

	svc.err = errors.New("db down: password=hunter2") // requests run one at a time here
	rec := cl.expect("POST", cartsPrefix+"/items", `{"productId":7}`, 500, "")
	if errorCode(t, rec) != "internal" || strings.Contains(rec.Body.String(), "hunter2") {
		t.Errorf("body = %s", rec.Body)
	}
	// Adding to an existing line needs no lookup, so it still works.
	cl.expect("POST", cartsPrefix+"/items", `{"productId":1}`, 200, added)
	cl.expect("GET", cartsPrefix, "", 200, cartJSON(2, "2599.98", line(laptopJSON, 2, "2599.98")))
}
