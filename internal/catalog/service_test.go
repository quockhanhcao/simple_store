package catalog

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	sqlcdb "github.com/quockhanhcao/simple_store/internal/db/sqlc"
)

// fakeRepo records the ListProducts arguments and returns canned rows or errors.
type fakeRepo struct {
	categories []sqlcdb.Category
	products   []sqlcdb.ListProductsRow
	product    sqlcdb.GetProductRow
	err        error

	gotParams sqlcdb.ListProductsParams
	gotID     int32
}

func (f *fakeRepo) ListCategories(context.Context) ([]sqlcdb.Category, error) {
	return f.categories, f.err
}

func (f *fakeRepo) ListProducts(_ context.Context, arg sqlcdb.ListProductsParams) ([]sqlcdb.ListProductsRow, error) {
	f.gotParams = arg
	return f.products, f.err
}

func (f *fakeRepo) GetProduct(_ context.Context, id int32) (sqlcdb.GetProductRow, error) {
	f.gotID = id
	return f.product, f.err
}

func TestListProductsSearchPattern(t *testing.T) {
	tests := []struct {
		name   string
		search string
		want   *string // nil: no filter
	}{
		{"empty", "", nil},
		{"spaces only", "   ", nil},
		{"tabs and newlines", "\t\n ", nil},
		{"plain", "Smart", ptr("%Smart%")},
		{"kept untrimmed", " Watch ", ptr("% Watch %")},
		{"percent is literal", "%", ptr(`%\%%`)},
		{"underscore is literal", "T_Shirt", ptr(`%T\_Shirt%`)},
		{"backslash is literal", `C:\`, ptr(`%C:\\%`)},
		{"backslash before wildcard", `\%`, ptr(`%\\\%%`)},
		{"case is kept", "smart", ptr("%smart%")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepo{}
			if _, err := NewService(repo).ListProducts(context.Background(), Filter{Search: tt.search}); err != nil {
				t.Fatal(err)
			}
			got := repo.gotParams.Search
			switch {
			case tt.want == nil && got != nil:
				t.Errorf("search %q: pattern = %q, want nil", tt.search, *got)
			case tt.want != nil && (got == nil || *got != *tt.want):
				t.Errorf("search %q: pattern = %v, want %q", tt.search, deref(got), *tt.want)
			}
		})
	}
}

func TestListProductsPassesCategoryID(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo)

	if _, err := svc.ListProducts(context.Background(), Filter{}); err != nil {
		t.Fatal(err)
	}
	if repo.gotParams.CategoryID != nil {
		t.Errorf("no filter: CategoryID = %d, want nil", *repo.gotParams.CategoryID)
	}

	if _, err := svc.ListProducts(context.Background(), Filter{CategoryID: ptr(int32(3))}); err != nil {
		t.Fatal(err)
	}
	if c := repo.gotParams.CategoryID; c == nil || *c != 3 {
		t.Errorf("CategoryID = %v, want 3", c)
	}
}

func TestListProductsMapsRows(t *testing.T) {
	repo := &fakeRepo{products: []sqlcdb.ListProductsRow{{
		Product: sqlcdb.Product{
			ID: 4, Name: "Smart Watch", Description: "d", Price: decimal.RequireFromString("299.99"),
			ImageURL: "/images/products/smartwatch.jpg", Stock: 40, CategoryID: 1,
		},
		Category: sqlcdb.Category{ID: 1, Name: "Electronics", Description: "not copied"},
	}}}
	got, err := NewService(repo).ListProducts(context.Background(), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	want := Product{
		ID: 4, Name: "Smart Watch", Description: "d", Price: decimal.RequireFromString("299.99"),
		Stock: 40, ImageURL: "/images/products/smartwatch.jpg", CategoryID: 1,
		Category: CategoryRef{ID: 1, Name: "Electronics"},
	}
	if len(got) != 1 || !equalProduct(got[0], want) {
		t.Errorf("got %+v, want [%+v]", got, want)
	}
}

func TestListsAreNeverNil(t *testing.T) {
	svc := NewService(&fakeRepo{}) // the fake returns nil slices
	products, err := svc.ListProducts(context.Background(), Filter{})
	if err != nil || products == nil {
		t.Errorf("ListProducts = %v, %v; want an empty non-nil slice", products, err)
	}
	categories, err := svc.ListCategories(context.Background())
	if err != nil || categories == nil {
		t.Errorf("ListCategories = %v, %v; want an empty non-nil slice", categories, err)
	}
}

func TestGetProduct(t *testing.T) {
	boom := errors.New("connection refused")
	tests := []struct {
		name    string
		repoErr error
		wantErr error // nil: success
	}{
		{"found", nil, nil},
		{"not found", pgx.ErrNoRows, ErrProductNotFound},
		{"wrapped not found", fmt.Errorf("query: %w", pgx.ErrNoRows), ErrProductNotFound},
		{"other error passes through", boom, boom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepo{err: tt.repoErr, product: sqlcdb.GetProductRow{
				Product:  sqlcdb.Product{ID: 7, Name: "ASP.NET Core in Action", CategoryID: 3},
				Category: sqlcdb.Category{ID: 3, Name: "Books"},
			}}
			p, err := NewService(repo).GetProduct(context.Background(), 7)
			if repo.gotID != 7 {
				t.Errorf("repo got id %d, want 7", repo.gotID)
			}
			if tt.wantErr == nil {
				if err != nil {
					t.Fatal(err)
				}
				if p.ID != 7 || p.Category != (CategoryRef{ID: 3, Name: "Books"}) {
					t.Errorf("got %+v", p)
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != ErrProductNotFound && errors.Is(err, ErrProductNotFound) {
				t.Errorf("a non-not-found error became ErrProductNotFound")
			}
		})
	}
}

func TestListErrorsPassThrough(t *testing.T) {
	boom := errors.New("boom")
	svc := NewService(&fakeRepo{err: boom})
	if _, err := svc.ListProducts(context.Background(), Filter{}); !errors.Is(err, boom) {
		t.Errorf("ListProducts err = %v, want boom", err)
	}
	if _, err := svc.ListCategories(context.Background()); !errors.Is(err, boom) {
		t.Errorf("ListCategories err = %v, want boom", err)
	}
}

// *sqlcdb.Queries must keep satisfying Repository; this fails to compile if sqlc output drifts.
var _ Repository = (*sqlcdb.Queries)(nil)

func ptr[T any](v T) *T { return &v }

func deref(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

// equalProduct compares Price with Decimal.Equal: == on decimal.Decimal compares the internal
// representation, so 299.99 and 299.990 would differ. Everything else is compared with ==.
func equalProduct(a, b Product) bool {
	if !a.Price.Equal(b.Price) {
		return false
	}
	a.Price, b.Price = decimal.Zero, decimal.Zero
	return a == b
}
