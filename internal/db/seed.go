package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	sqlcdb "github.com/quockhanhcao/simple_store/internal/db/sqlc"
)

// The demo account, as in the C# DbSeeder.
const (
	DemoUserEmail    = "demo@simplestore.local"
	DemoUserPassword = "Demo123!"
	demoUserFullName = "Demo User"
)

type seedCategory struct{ name, description string }

type seedProduct struct {
	name, description string
	price             string // parsed with decimal, never a float literal
	stock             int32
	category          string // looked up by name, like the C# seeder
	imageURL          string
}

// The catalog from the C# DbSeeder.cs, in the same order (so identities are 1..4 and 1..10
// on a fresh database).
var seedCategories = []seedCategory{
	{"Electronics", "Electronic devices and accessories"},
	{"Clothing", "Fashion and apparel"},
	{"Books", "Books and educational materials"},
	{"Home & Garden", "Home and garden products"},
}

var seedProducts = []seedProduct{
	{"Wireless Headphones", "Premium wireless headphones with noise cancellation", "199.99", 50, "Electronics", "/images/products/headphones.jpg"},
	{"Smartphone Pro", "Latest flagship smartphone with advanced camera", "999.99", 30, "Electronics", "/images/products/smartphone.jpg"},
	{"Laptop Ultra", "High-performance ultrabook for professionals", "1499.99", 20, "Electronics", "/images/products/laptop.jpg"},
	{"Smart Watch", "Feature-rich smartwatch with health monitoring", "299.99", 40, "Electronics", "/images/products/smartwatch.jpg"},
	{"Classic T-Shirt", "Comfortable cotton t-shirt in various colors", "29.99", 100, "Clothing", "/images/products/tshirt.jpg"},
	{"Denim Jeans", "Premium quality denim jeans", "79.99", 75, "Clothing", "/images/products/jeans.jpg"},
	{"ASP.NET Core in Action", "Complete guide to building web apps with ASP.NET Core", "49.99", 60, "Books", "/images/products/aspnet-book.jpg"},
	{"Clean Code", "A Handbook of Agile Software Craftsmanship", "39.99", 55, "Books", "/images/products/clean-code.jpg"},
	{"Garden Tool Set", "Complete set of essential garden tools", "89.99", 35, "Home & Garden", "/images/products/garden-tools.jpg"},
	{"Indoor Plant Kit", "Starter kit for indoor plants with pots and soil", "34.99", 45, "Home & Garden", "/images/products/plant-kit.jpg"},
}

// Seed inserts the demo catalog and the demo user. Each part is skipped if it already exists,
// so running it on every startup is safe:
//   - categories only if the table is empty
//   - products only if the table is empty
//   - the demo user only if no user has its normalized email
//
// Everything runs in one transaction behind a transaction-scoped advisory lock: a second store
// starting at the same time waits, then sees the committed rows and skips.
//
// hashPassword and newSecurityStamp come from package identity. They are passed in because db
// is the bottom layer and must not import a service package (identity imports db).
func Seed(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger,
	hashPassword func(string) (string, error), newSecurityStamp func() (string, error),
) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("seed: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op after Commit; the error is irrelevant

	q := sqlcdb.New(tx)
	if err := q.AcquireSeedLock(ctx); err != nil {
		return fmt.Errorf("seed: lock: %w", err)
	}
	if err := seedCatalogCategories(ctx, q, logger); err != nil {
		return err
	}
	if err := seedCatalogProducts(ctx, q, logger); err != nil {
		return err
	}
	if err := seedDemoUser(ctx, q, logger, hashPassword, newSecurityStamp); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("seed: commit: %w", err)
	}
	return nil
}

func seedCatalogCategories(ctx context.Context, q *sqlcdb.Queries, logger *slog.Logger) error {
	exists, err := q.AnyCategories(ctx)
	if err != nil {
		return fmt.Errorf("seed: check categories: %w", err)
	}
	if exists {
		logger.Debug("seed: categories exist, skipping")
		return nil
	}
	for _, c := range seedCategories {
		if _, err := q.SeedCategory(ctx, sqlcdb.SeedCategoryParams{Name: c.name, Description: c.description}); err != nil {
			return fmt.Errorf("seed: category %q: %w", c.name, err)
		}
	}
	logger.Info("seed: categories inserted", "count", len(seedCategories))
	return nil
}

func seedCatalogProducts(ctx context.Context, q *sqlcdb.Queries, logger *slog.Logger) error {
	exists, err := q.AnyProducts(ctx)
	if err != nil {
		return fmt.Errorf("seed: check products: %w", err)
	}
	if exists {
		logger.Debug("seed: products exist, skipping")
		return nil
	}
	// Look categories up by name, not by the ids SeedCategory returned: the categories may
	// have been seeded by an earlier run (C#: Categories.FirstAsync(c => c.Name == ...)).
	ids := make(map[string]int32, len(seedCategories))
	for _, p := range seedProducts {
		id, ok := ids[p.category]
		if !ok {
			id, err = q.GetCategoryIDByName(ctx, p.category)
			if err != nil {
				return fmt.Errorf("seed: category %q for product %q: %w", p.category, p.name, MapError(err))
			}
			ids[p.category] = id
		}
		err := q.SeedProduct(ctx, sqlcdb.SeedProductParams{
			Name:        p.name,
			Description: p.description,
			Price:       decimal.RequireFromString(p.price),
			Stock:       p.stock,
			ImageURL:    p.imageURL,
			CategoryID:  id,
		})
		if err != nil {
			return fmt.Errorf("seed: product %q: %w", p.name, err)
		}
	}
	logger.Info("seed: products inserted", "count", len(seedProducts))
	return nil
}

func seedDemoUser(ctx context.Context, q *sqlcdb.Queries, logger *slog.Logger,
	hashPassword func(string) (string, error), newSecurityStamp func() (string, error),
) error {
	normalized := strings.ToUpper(DemoUserEmail) // Identity normalizes with ToUpperInvariant
	_, err := q.GetUserByNormalizedEmail(ctx, &normalized)
	if err == nil {
		logger.Debug("seed: demo user exists, skipping")
		return nil
	}
	if err = MapError(err); !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("seed: find demo user: %w", err)
	}

	// Only hash when we actually insert: argon2id costs 64 MiB and tens of milliseconds.
	hash, err := hashPassword(DemoUserPassword)
	if err != nil {
		return fmt.Errorf("seed: hash demo password: %w", err)
	}
	stamp, err := newSecurityStamp()
	if err != nil {
		return fmt.Errorf("seed: demo security stamp: %w", err)
	}
	email := DemoUserEmail
	concurrency := uuid.NewV4().String()
	err = q.CreateUser(ctx, sqlcdb.CreateUserParams{
		ID:                 uuid.NewV4().String(), // Identity's default: Guid.NewGuid().ToString()
		FullName:           demoUserFullName,
		UserName:           &email, // the user name is the email, as in C#
		NormalizedUserName: &normalized,
		Email:              &email,
		NormalizedEmail:    &normalized,
		EmailConfirmed:     true,
		PasswordHash:       &hash,
		SecurityStamp:      &stamp,
		ConcurrencyStamp:   &concurrency,
	})
	if err != nil {
		return fmt.Errorf("seed: create demo user: %w", MapError(err))
	}
	logger.Info("seed: demo user created", "email", DemoUserEmail)
	return nil
}
