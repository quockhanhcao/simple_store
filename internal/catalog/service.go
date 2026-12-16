package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/quockhanhcao/simple_store/internal/db"
	sqlcdb "github.com/quockhanhcao/simple_store/internal/db/sqlc"
)

// Repository is the data access the service needs, declared here by its consumer.
// *sqlcdb.Queries satisfies it as is; tests pass a fake.
type Repository interface {
	ListCategories(ctx context.Context) ([]sqlcdb.Category, error)
	ListProducts(ctx context.Context, arg sqlcdb.ListProductsParams) ([]sqlcdb.ListProductsRow, error)
	GetProduct(ctx context.Context, id int32) (sqlcdb.GetProductRow, error)
}

// Service holds the catalog rules. It is safe for concurrent use.
type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// ListCategories returns every category, in database order (the C# source has no ORDER BY).
func (s *Service) ListCategories(ctx context.Context) ([]Category, error) {
	rows, err := s.repo.ListCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	out := make([]Category, len(rows)) // never nil: an empty result is [] in JSON
	for i, r := range rows {
		out[i] = Category{ID: r.ID, Name: r.Name, Description: r.Description}
	}
	return out, nil
}

// ListProducts returns the products matching f, each with its category.
func (s *Service) ListProducts(ctx context.Context, f Filter) ([]Product, error) {
	rows, err := s.repo.ListProducts(ctx, sqlcdb.ListProductsParams{
		CategoryID: f.CategoryID,
		Search:     searchPattern(f.Search),
	})
	if err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}
	out := make([]Product, len(rows))
	for i, r := range rows {
		out[i] = toProduct(r.Product, r.Category)
	}
	return out, nil
}

// GetProduct returns one product with its category, or ErrProductNotFound.
func (s *Service) GetProduct(ctx context.Context, id int32) (Product, error) {
	row, err := s.repo.GetProduct(ctx, id)
	if err != nil {
		if err = db.MapError(err); errors.Is(err, db.ErrNotFound) {
			return Product{}, ErrProductNotFound
		}
		return Product{}, fmt.Errorf("get product %d: %w", id, err)
	}
	return toProduct(row.Product, row.Category), nil
}

// searchPattern turns the user's search text into a LIKE pattern, or nil for "no filter".
//
// C#: if (!string.IsNullOrWhiteSpace(searchTerm)) Where(Name.Contains(searchTerm) || ...).
// So a blank or whitespace-only search means no filter, but any other search is used as typed,
// untrimmed: " Watch" matches "Smart Watch" but not "Watch" at the start of a string.
// Contains is a literal substring, so the LIKE wildcards and the escape character are escaped.
func searchPattern(search string) *string {
	if strings.TrimSpace(search) == "" {
		return nil
	}
	p := "%" + likeEscaper.Replace(search) + "%"
	return &p
}

// likeEscaper escapes the escape character first (Replacer applies all pairs in one pass,
// so "\" is never escaped twice), then the two LIKE wildcards. The query says ESCAPE '\'.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func toProduct(p sqlcdb.Product, c sqlcdb.Category) Product {
	return Product{
		ID:          p.ID,
		Name:        p.Name,
		Description: p.Description,
		Price:       p.Price,
		Stock:       p.Stock,
		ImageURL:    p.ImageURL,
		CategoryID:  p.CategoryID,
		Category:    CategoryRef{ID: c.ID, Name: c.Name},
	}
}
