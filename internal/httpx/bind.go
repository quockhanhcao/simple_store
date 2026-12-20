package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"
)

// The validator engine is process-wide (gin owns it), so it is configured once here.
func init() {
	v, ok := binding.Validator.Engine().(*validator.Validate)
	if !ok {
		panic("httpx: gin's validator engine is not go-playground/validator")
	}
	// FieldError.Field() and Namespace() use the wire name (json, else form, else uri),
	// so the "fields" keys in a 422 match what the client sent.
	v.RegisterTagNameFunc(wireName)
	// notblank = C#'s [Required]: "", "   " and "\t" all fail. Plain `required` only rejects "".
	if err := v.RegisterValidation("notblank", validators.NotBlank); err != nil {
		panic(err)
	}
}

func wireName(f reflect.StructField) string {
	for _, key := range []string{"json", "form", "uri"} {
		name, _, _ := strings.Cut(f.Tag.Get(key), ",")
		if name == "-" {
			return ""
		}
		if name != "" {
			return name
		}
	}
	return "" // validator falls back to the Go field name
}

var (
	errBodyEmpty    = &APIError{Status: 400, Code: "bad_request", Message: "The request body is empty."}
	errBodyNotJSON  = &APIError{Status: 400, Code: "bad_request", Message: "The request body is not valid JSON."}
	errBodyTrailing = &APIError{Status: 400, Code: "bad_request", Message: "The request body must contain a single JSON value."}
	errBadValue     = &APIError{Status: 400, Code: "bad_request", Message: "The request contains a value that is not valid."}
	errBodyTooLarge = &APIError{Status: 413, Code: "payload_too_large", Message: "The request body is too large."}
)

// BindJSON decodes the body into dst (a pointer to a struct) and validates it.
// Unknown fields and trailing data are rejected. The error is always an *APIError
// (400, 413 or 422) except for programming mistakes, which stay plain errors (500).
// Handlers pass it straight to Abort.
func BindJSON(c *gin.Context, dst any) error {
	if c.Request.Body == nil || c.Request.Body == http.NoBody {
		return errBodyEmpty
	}
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return bindError(err, dst)
	}
	// Decode stops after the first value: `{"a":1} {"b":2}` or `{"a":1} junk` would pass.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return errBodyTooLarge
		}
		return errBodyTrailing
	}
	return bindError(binding.Validator.ValidateStruct(dst), dst)
}

// BindQuery binds the query string using `form` tags and validates.
func BindQuery(c *gin.Context, dst any) error {
	return bindError(c.ShouldBindQuery(dst), dst)
}

// BindURI binds path parameters using `uri` tags and validates.
func BindURI(c *gin.Context, dst any) error {
	return bindError(c.ShouldBindUri(dst), dst)
}

// bindError turns a decode/bind/validate error into the response the client should see.
func bindError(err error, dst any) error {
	if err == nil {
		return nil
	}
	if verrs, ok := errors.AsType[validator.ValidationErrors](err); ok {
		return validationError(verrs, dst)
	}
	if _, ok := errors.AsType[*validator.InvalidValidationError](err); ok {
		return fmt.Errorf("httpx: bind: %w", err) // dst is not a struct: our bug, 500
	}
	if _, ok := errors.AsType[*json.InvalidUnmarshalError](err); ok {
		return fmt.Errorf("httpx: bind: %w", err) // dst is not a pointer: our bug, 500
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return errBodyTooLarge
	}
	if errors.Is(err, io.EOF) {
		return errBodyEmpty
	}
	if _, ok := errors.AsType[*json.SyntaxError](err); ok || errors.Is(err, io.ErrUnexpectedEOF) {
		return errBodyNotJSON
	}
	if te, ok := errors.AsType[*json.UnmarshalTypeError](err); ok && te.Field != "" {
		return &APIError{Status: 400, Code: "bad_request", Message: errBadValue.Message,
			Fields: map[string]string{jsonPath(te.Field): "The value is not valid."}}
	}
	if field, ok := unknownField(err); ok {
		return &APIError{Status: 400, Code: "bad_request", Message: "The request body contains an unknown field.",
			Fields: map[string]string{field: "This field is not allowed."}}
	}
	// Everything else is a value gin could not convert: strconv.NumError for
	// ?categoryId=abc or /products/abc, a bad bool, a bad time, an UnmarshalTypeError
	// at the top level... All of them are the client's fault, so 400. The details
	// mention Go types, so they are not sent back.
	return errBadValue
}

// jsonPath rewrites encoding/json's "items.0.quantity" into the validator's
// "items[0].quantity", so 400 and 422 responses name nested fields the same way.
func jsonPath(field string) string {
	var b strings.Builder
	for i, seg := range strings.Split(field, ".") {
		if _, err := strconv.Atoi(seg); err == nil && i > 0 {
			b.WriteString("[")
			b.WriteString(seg)
			b.WriteString("]")
			continue
		}
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(seg)
	}
	return b.String()
}

// unknownField pulls the name out of encoding/json's `json: unknown field "x"`. It is a
// plain errors.New with no type to match on, so the text is the only handle.
func unknownField(err error) (string, bool) {
	rest, ok := strings.CutPrefix(err.Error(), "json: unknown field ")
	if !ok {
		return "", false
	}
	name, err := strconv.Unquote(rest)
	return name, err == nil
}

func validationError(verrs validator.ValidationErrors, dst any) *APIError {
	root := reflect.TypeOf(dst)
	fields := make(map[string]string, len(verrs))
	for _, fe := range verrs {
		key := fe.Namespace()
		if _, rest, ok := strings.Cut(key, "."); ok {
			key = rest // drop the root struct's type name: "registerRequest.email" → "email"
		}
		if _, dup := fields[key]; !dup {
			fields[key] = fieldMessage(fe, root)
		}
	}
	return &APIError{Status: 422, Code: "validation_failed",
		Message: "One or more validation errors occurred.", Fields: fields}
}

// fieldMessage writes the message in the wording of C#'s DataAnnotations defaults.
// The field's `display` tag plays the part of [Display(Name=...)]; without one, the Go
// field name is used, as C# uses the property name. A `msg_<tag>` struct tag overrides
// the message for one rule, like C#'s ErrorMessage = "...".
func fieldMessage(fe validator.FieldError, root reflect.Type) string {
	f, parent, _ := lookupField(root, fe.StructNamespace())
	if msg, ok := f.Tag.Lookup("msg_" + fe.Tag()); ok {
		return msg
	}
	name := displayName(f, fe.StructField())

	switch fe.Tag() {
	case "required", "notblank":
		return fmt.Sprintf("The %s field is required.", name)
	case "email":
		return fmt.Sprintf("The %s field is not a valid e-mail address.", name)
	case "min", "max", "gte", "lte":
		return rangeMessage(name, fe.Kind(), f.Tag.Get("binding"))
	case "eqfield":
		other, _ := lookupDirect(parent, fe.Param())
		return fmt.Sprintf("'%s' and '%s' do not match.", name, displayName(other, fe.Param()))
	case "oneof":
		return fmt.Sprintf("The field %s must be one of: %s.", name, strings.Join(strings.Fields(fe.Param()), ", "))
	default:
		return fmt.Sprintf("The field %s is invalid.", name)
	}
}

// rangeMessage reads both bounds from the binding tag, so `min=6,max=100` gives the one
// StringLength(100, MinimumLength = 6) sentence whichever bound failed.
func rangeMessage(name string, kind reflect.Kind, bindingTag string) string {
	var lo, hi string
	for rule := range strings.SplitSeq(bindingTag, ",") {
		key, val, _ := strings.Cut(rule, "=")
		switch key {
		case "min", "gte":
			lo = val
		case "max", "lte":
			hi = val
		}
	}
	if kind == reflect.String {
		switch {
		case lo != "" && hi != "":
			return fmt.Sprintf("The field %s must be a string with a minimum length of %s and a maximum length of %s.", name, lo, hi)
		case hi != "":
			return fmt.Sprintf("The field %s must be a string with a maximum length of %s.", name, hi)
		default:
			return fmt.Sprintf("The field %s must be a string with a minimum length of %s.", name, lo)
		}
	}
	switch {
	case lo != "" && hi != "":
		return fmt.Sprintf("The field %s must be between %s and %s.", name, lo, hi)
	case hi != "":
		return fmt.Sprintf("The field %s must be at most %s.", name, hi)
	default:
		return fmt.Sprintf("The field %s must be at least %s.", name, lo)
	}
}

func displayName(f reflect.StructField, fallback string) string {
	if d := f.Tag.Get("display"); d != "" {
		return d
	}
	if f.Name != "" {
		return f.Name
	}
	return fallback
}

// lookupField follows a validator StructNamespace ("req.Items[0].Quantity") from the root
// type and returns the field and the struct that holds it. ok is false if the path
// cannot be followed; the zero StructField then just means "no tags".
func lookupField(root reflect.Type, ns string) (f reflect.StructField, parent reflect.Type, ok bool) {
	segs := strings.Split(ns, ".")
	t := root
	for _, seg := range segs[1:] { // segs[0] is the root type's name
		name, _, _ := strings.Cut(seg, "[")
		parent = elem(t)
		if f, ok = lookupDirect(parent, name); !ok {
			return reflect.StructField{}, nil, false
		}
		t = f.Type
	}
	return f, parent, ok
}

func lookupDirect(t reflect.Type, name string) (reflect.StructField, bool) {
	if t == nil || t.Kind() != reflect.Struct {
		return reflect.StructField{}, false
	}
	return t.FieldByName(name)
}

// elem strips pointers, slices, arrays and maps down to the type that holds fields.
func elem(t reflect.Type) reflect.Type {
	for t != nil {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			t = t.Elem()
		default:
			return t
		}
	}
	return nil
}
