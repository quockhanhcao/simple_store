package httpx

import (
	"encoding/json"
	"testing"

	"github.com/shopspring/decimal"
)

func TestMoneyMarshal(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"100":      "100.00",
		"12.5":     "12.50",
		"0":        "0.00",
		"0.1":      "0.10",
		"-3.4":     "-3.40",
		"1299.99":  "1299.99",
		"1.005":    "1.01", // half away from zero (numeric(18,2) never has a third decimal anyway)
		"-1.005":   "-1.01",
		"99999.99": "99999.99",
	} {
		got, err := json.Marshal(Money(decimal.RequireFromString(in)))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("Marshal(%s) = %s, want %s", in, got, want)
		}
	}
}

// In a DTO the price is a bare number, both as a value and as a pointer field.
func TestMoneyInStruct(t *testing.T) {
	t.Parallel()
	p := Money(decimal.NewFromInt(5))
	got, err := json.Marshal(struct {
		Price Money  `json:"price"`
		Total *Money `json:"total"`
		None  *Money `json:"none"`
	}{Money(decimal.RequireFromString("19.9")), &p, nil})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"price":19.90,"total":5.00,"none":null}`; string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestMoneyUnmarshal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{`12.5`, "12.5", false},
		{`100`, "100", false},
		{`1e2`, "100", false},
		{`-0.01`, "-0.01", false},
		{`"12.5"`, "", true}, // the contract says number, so a string is rejected
		{`true`, "", true},
		{`{}`, "", true},
	}
	for _, tt := range tests {
		var v struct {
			Price Money `json:"price"`
		}
		err := json.Unmarshal([]byte(`{"price":`+tt.in+`}`), &v)
		if tt.wantErr {
			if err == nil {
				t.Errorf("Unmarshal(%s): want an error", tt.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("Unmarshal(%s): %v", tt.in, err)
			continue
		}
		if !v.Price.Decimal().Equal(decimal.RequireFromString(tt.want)) {
			t.Errorf("Unmarshal(%s) = %s, want %s", tt.in, v.Price.Decimal(), tt.want)
		}
	}
}

func TestMoneyUnmarshalNullKeepsValue(t *testing.T) {
	t.Parallel()
	v := struct {
		Price Money `json:"price"`
	}{Money(decimal.NewFromInt(7))}
	if err := json.Unmarshal([]byte(`{"price":null}`), &v); err != nil {
		t.Fatal(err)
	}
	if !v.Price.Decimal().Equal(decimal.NewFromInt(7)) {
		t.Errorf("null changed the value to %s", v.Price.Decimal())
	}
}
