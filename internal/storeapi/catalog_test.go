package storeapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/quockhanhcao/simple_store/internal/catalog"
	"github.com/quockhanhcao/simple_store/internal/config"
	"github.com/shopspring/decimal"
)

var _ catalogService = (*catalog.Service)(nil) // the real service fits the handler's interface

// fakeCatalog returns canned data and records the last filter and id it was given.
type fakeCatalog struct {
	categories []catalog.Category
	products   []catalog.Product
	err        error

	mu         sync.Mutex
	lastFilter *catalog.Filter
	lastID     int32
}

func (f *fakeCatalog) ListCategories(context.Context) ([]catalog.Category, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.categories, nil
}

func (f *fakeCatalog) ListProducts(_ context.Context, flt catalog.Filter) ([]catalog.Product, error) {
	f.mu.Lock()
	f.lastFilter = &flt
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.products, nil
}

func (f *fakeCatalog) GetProduct(_ context.Context, id int32) (catalog.Product, error) {
	f.mu.Lock()
	f.lastID = id
	f.mu.Unlock()
	if f.err != nil {
		return catalog.Product{}, f.err
	}
	for _, p := range f.products {
		if p.ID == id {
			return p, nil
		}
	}
	return catalog.Product{}, catalog.ErrProductNotFound
}

var (
	laptop = catalog.Product{
		ID: 1, Name: "Laptop Pro 15", Description: "Fast", Price: decimal.RequireFromString("1299.99"),
		Stock: 25, ImageURL: "/images/products/laptop.jpg", CategoryID: 1,
		Category: catalog.CategoryRef{ID: 1, Name: "Electronics"},
	}
	book = catalog.Product{
		ID: 7, Name: "ASP.NET Core in Action", Description: "A book", Price: decimal.NewFromInt(45),
		Stock: 40, ImageURL: "/images/products/aspnet-book.jpg", CategoryID: 3,
		Category: catalog.CategoryRef{ID: 3, Name: "Books"},
	}
)

func newCatalogRouter(t *testing.T, svc *fakeCatalog) http.Handler {
	t.Helper()
	return NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), &config.Config{Env: "Production"}, Deps{Catalog: svc})
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// errorCode decodes the envelope and returns error.code.
func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("not the error envelope: %v (%s)", err, rec.Body)
	}
	return env.Error.Code
}

func TestListCategories(t *testing.T) {
	t.Parallel()
	svc := &fakeCatalog{categories: []catalog.Category{{ID: 1, Name: "Electronics", Description: "Gadgets"}}}
	rec := get(newCatalogRouter(t, svc), "/api/v1/categories")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if want := `[{"id":1,"name":"Electronics","description":"Gadgets"}]`; rec.Body.String() != want {
		t.Errorf("body = %s, want %s", rec.Body, want)
	}
}

// Empty lists are [] (not null) even if a service ever returns a nil slice.
func TestEmptyListsAreArrays(t *testing.T) {
	t.Parallel()
	h := newCatalogRouter(t, &fakeCatalog{})
	for _, path := range []string{"/api/v1/categories", "/api/v1/products"} {
		if rec := get(h, path); rec.Code != http.StatusOK || rec.Body.String() != "[]" {
			t.Errorf("GET %s = %d %s, want 200 []", path, rec.Code, rec.Body)
		}
	}
}

func TestListProductsBody(t *testing.T) {
	t.Parallel()
	rec := get(newCatalogRouter(t, &fakeCatalog{products: []catalog.Product{laptop, book}}), "/api/v1/products")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	want := `[{"id":1,"name":"Laptop Pro 15","description":"Fast","price":1299.99,"stock":25,` +
		`"imageUrl":"/images/products/laptop.jpg","categoryId":1,"category":{"id":1,"name":"Electronics"}},` +
		`{"id":7,"name":"ASP.NET Core in Action","description":"A book","price":45.00,"stock":40,` +
		`"imageUrl":"/images/products/aspnet-book.jpg","categoryId":3,"category":{"id":3,"name":"Books"}}]`
	if rec.Body.String() != want {
		t.Errorf("body =\n%s\nwant\n%s", rec.Body, want)
	}
}

func TestListProductsQuery(t *testing.T) {
	t.Parallel()
	three := int32(3)
	zero := int32(0)
	tests := []struct {
		name, query  string
		wantStatus   int
		wantCategory *int32
		wantSearch   string
	}{
		{"no query", "", 200, nil, ""},
		{"category and search", "?categoryId=3&search=Smart", 200, &three, "Smart"},
		{"empty categoryId means no filter", "?categoryId=&search=x", 200, nil, "x"},
		{"blank categoryId means no filter", "?categoryId=%20%20", 200, nil, ""},
		{"categoryId=0 is a real filter", "?categoryId=0", 200, &zero, ""},
		{"search is passed untrimmed", "?search=%20Watch%20", 200, nil, " Watch "},
		{"percent is passed as typed (the service escapes it)", "?search=%25", 200, nil, "%"},
		{"categoryId not an int", "?categoryId=abc", 400, nil, ""},
		{"categoryId overflows int32", "?categoryId=3000000000", 400, nil, ""},
		{"categoryId with spaces is trimmed, like C#", "?categoryId=%203%20", 200, &three, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := &fakeCatalog{}
			rec := get(newCatalogRouter(t, svc), "/api/v1/products"+tt.query)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if tt.wantStatus != http.StatusOK {
				if code := errorCode(t, rec); code != "bad_request" {
					t.Errorf("code = %q, want bad_request", code)
				}
				if svc.lastFilter != nil {
					t.Error("the service was called despite a bad query")
				}
				return
			}
			got := svc.lastFilter
			if got == nil {
				t.Fatal("the service was not called")
			}
			if (got.CategoryID == nil) != (tt.wantCategory == nil) ||
				(got.CategoryID != nil && *got.CategoryID != *tt.wantCategory) {
				t.Errorf("CategoryID = %v, want %v", deref(got.CategoryID), deref(tt.wantCategory))
			}
			if got.Search != tt.wantSearch {
				t.Errorf("Search = %q, want %q", got.Search, tt.wantSearch)
			}
		})
	}
}

func deref(p *int32) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestGetProduct(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, path string
		svcErr     error
		wantStatus int
		wantCode   string // for errors
		wantID     int32  // the id the service saw; 0 = not called
	}{
		{"found", "/api/v1/products/7", nil, 200, "", 7},
		{"missing", "/api/v1/products/999", nil, 404, "not_found", 999},
		{"zero is a 404, not a 422", "/api/v1/products/0", nil, 404, "not_found", 0},
		{"not an int", "/api/v1/products/abc", nil, 400, "bad_request", 0},
		{"overflow", "/api/v1/products/99999999999", nil, 400, "bad_request", 0},
		{"service failure is a 500", "/api/v1/products/7", errors.New("db down: password=hunter2"), 500, "internal", 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := &fakeCatalog{products: []catalog.Product{laptop, book}, err: tt.svcErr}
			rec := get(newCatalogRouter(t, svc), tt.path)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if svc.lastID != tt.wantID {
				t.Errorf("service saw id %d, want %d", svc.lastID, tt.wantID)
			}
			if strings.Contains(rec.Body.String(), "hunter2") {
				t.Errorf("internal error leaked: %s", rec.Body)
			}
			if tt.wantStatus == http.StatusOK {
				var p map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
					t.Fatal(err)
				}
				if p["name"] != "ASP.NET Core in Action" || p["price"] != float64(45) {
					t.Errorf("body = %s", rec.Body)
				}
				if !strings.Contains(rec.Body.String(), `"price":45.00`) {
					t.Errorf("price is not a 2-decimal number: %s", rec.Body)
				}
				return
			}
			if code := errorCode(t, rec); code != tt.wantCode {
				t.Errorf("code = %q, want %q", code, tt.wantCode)
			}
		})
	}
}

func TestListErrorsAre500(t *testing.T) {
	t.Parallel()
	h := newCatalogRouter(t, &fakeCatalog{err: errors.New("boom")})
	for _, path := range []string{"/api/v1/categories", "/api/v1/products"} {
		rec := get(h, path)
		if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" {
			t.Errorf("GET %s = %d %s, want 500 internal", path, rec.Code, rec.Body)
		}
	}
}
