package catalog

import "errors"

// ErrProductNotFound is returned by GetProduct when no product has the id. storeapi maps it to 404.
var ErrProductNotFound = errors.New("catalog: product not found")
