package httpx

import (
	"bytes"
	"encoding/json"
	"reflect"

	"github.com/shopspring/decimal"
)

type Money decimal.Decimal

func (m Money) Decimal() decimal.Decimal { return decimal.Decimal(m) }

func (m Money) MarshalJSON() ([]byte, error) {
	return []byte(decimal.Decimal(m).StringFixed(2)), nil
}

func (m *Money) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte("null")) {
		return nil
	}
	if len(data) > 0 && data[0] == '"' {
		return &json.UnmarshalTypeError{Value: "string", Type: reflect.TypeFor[Money]()}
	}
	var d decimal.Decimal
	if err := d.UnmarshalJSON(data); err != nil {
		return &json.UnmarshalTypeError{Value: "number " + string(data), Type: reflect.TypeFor[Money]()}
	}
	*m = Money(d)
	return nil
}
