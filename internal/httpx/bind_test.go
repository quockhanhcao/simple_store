package httpx

import (
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type bindItem struct {
	Quantity int `json:"quantity" binding:"min=1"`
}

// bindRegister mirrors the C# RegisterModel, plus a Money field and a nested list.
type bindRegister struct {
	Email           string     `json:"email" binding:"required,email"`
	FullName        string     `json:"fullName" display:"Full name" binding:"notblank,max=100"`
	Password        string     `json:"password" binding:"required,min=6,max=100"`
	ConfirmPassword string     `json:"confirmPassword" display:"Confirm password" binding:"eqfield=Password" msg_eqfield:"The passwords don't match."`
	Price           *Money     `json:"price"`
	Items           []bindItem `json:"items" binding:"dive"`
}

type bindCompare struct {
	A string `json:"a" display:"Value"`
	B string `json:"b" display:"Repeat value" binding:"eqfield=A"`
}

type bindQuery struct {
	CategoryID *int32 `form:"categoryId"`
	Page       int    `form:"page" binding:"omitempty,min=1,max=50"`
	Status     string `form:"status" binding:"omitempty,oneof=Pending Shipped"`
}

type bindURI struct {
	ID int32 `uri:"id"`
}

func newBindEngine(t *testing.T) *gin.Engine {
	t.Helper()
	r := gin.New()
	r.Use(ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil))
	ok := func(c *gin.Context, err error) {
		if err != nil {
			Abort(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
	r.POST("/register", MaxBody(1024), func(c *gin.Context) {
		var req bindRegister
		ok(c, BindJSON(c, &req))
	})
	r.POST("/compare", func(c *gin.Context) {
		var req bindCompare
		ok(c, BindJSON(c, &req))
	})
	r.POST("/not-a-pointer", func(c *gin.Context) {
		var req bindCompare
		ok(c, BindJSON(c, req))
	})
	r.GET("/query", func(c *gin.Context) {
		var q bindQuery
		ok(c, BindQuery(c, &q))
	})
	r.GET("/items/:id", func(c *gin.Context) {
		var u bindURI
		ok(c, BindURI(c, &u))
	})
	return r
}

const validRegister = `{"email":"a@b.co","fullName":"Ann","password":"secret1","confirmPassword":"secret1"}`

func TestBind(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, method, path, body string
		wantStatus               int
		wantCode                 string
		wantMessage              string            // checked when not ""
		wantFields               map[string]string // checked exactly when not nil
	}{
		// JSON: success
		{name: "valid", method: "POST", path: "/register", body: validRegister, wantStatus: 204},
		{name: "valid with money and items", method: "POST", path: "/register",
			body:       `{"email":"a@b.co","fullName":"Ann","password":"secret1","confirmPassword":"secret1","price":12.5,"items":[{"quantity":2}]}`,
			wantStatus: 204},

		// JSON: 400
		{name: "empty body", method: "POST", path: "/register", body: "",
			wantStatus: 400, wantCode: "bad_request", wantMessage: "The request body is empty."},
		{name: "syntax error", method: "POST", path: "/register", body: `{"email":`,
			wantStatus: 400, wantCode: "bad_request", wantMessage: "The request body is not valid JSON."},
		{name: "not JSON at all", method: "POST", path: "/register", body: `email=a`,
			wantStatus: 400, wantCode: "bad_request", wantMessage: "The request body is not valid JSON."},
		{name: "wrong type", method: "POST", path: "/register", body: `{"email":1}`,
			wantStatus: 400, wantCode: "bad_request", wantFields: map[string]string{"email": "The value is not valid."}},
		{name: "wrong type, nested", method: "POST", path: "/register", body: `{"items":[{"quantity":"2"}]}`,
			wantStatus: 400, wantCode: "bad_request", wantFields: map[string]string{"items[0].quantity": "The value is not valid."}},
		{name: "money as a string", method: "POST", path: "/register", body: `{"price":"12.50"}`,
			wantStatus: 400, wantCode: "bad_request", wantMessage: "The request contains a value that is not valid."},
		{name: "unknown field", method: "POST", path: "/register", body: `{"email":"a@b.co","isAdmin":true}`,
			wantStatus: 400, wantCode: "bad_request", wantFields: map[string]string{"isAdmin": "This field is not allowed."}},
		{name: "trailing value", method: "POST", path: "/register", body: validRegister + ` {}`,
			wantStatus: 400, wantCode: "bad_request", wantMessage: "The request body must contain a single JSON value."},
		{name: "trailing junk", method: "POST", path: "/register", body: validRegister + `x`,
			wantStatus: 400, wantCode: "bad_request"},
		{name: "array instead of object", method: "POST", path: "/register", body: `[]`,
			wantStatus: 400, wantCode: "bad_request", wantMessage: "The request contains a value that is not valid."},

		// JSON: 413
		{name: "too large", method: "POST", path: "/register", body: `{"fullName":"` + strings.Repeat("x", 2000) + `"}`,
			wantStatus: 413, wantCode: "payload_too_large"},
		{name: "too large in trailing data", method: "POST", path: "/register", body: validRegister + strings.Repeat(" ", 2000),
			wantStatus: 413, wantCode: "payload_too_large"},

		// JSON: 422, in C# DataAnnotations wording
		{name: "everything missing", method: "POST", path: "/register", body: `{}`,
			wantStatus: 422, wantCode: "validation_failed", wantMessage: "One or more validation errors occurred.",
			wantFields: map[string]string{
				"email":    "The Email field is required.",
				"fullName": "The Full name field is required.",
				"password": "The Password field is required.",
			}},
		{name: "null body is an empty object", method: "POST", path: "/register", body: `null`,
			wantStatus: 422, wantCode: "validation_failed"},
		{name: "blank full name", method: "POST", path: "/register",
			body:       `{"email":"a@b.co","fullName":" \t ","password":"secret1","confirmPassword":"secret1"}`,
			wantStatus: 422, wantFields: map[string]string{"fullName": "The Full name field is required."}},
		{name: "bad email", method: "POST", path: "/register",
			body:       `{"email":"nope","fullName":"Ann","password":"secret1","confirmPassword":"secret1"}`,
			wantStatus: 422, wantFields: map[string]string{"email": "The Email field is not a valid e-mail address."}},
		{name: "full name too long", method: "POST", path: "/register",
			body:       `{"email":"a@b.co","fullName":"` + strings.Repeat("é", 101) + `","password":"secret1","confirmPassword":"secret1"}`,
			wantStatus: 422, wantFields: map[string]string{"fullName": "The field Full name must be a string with a maximum length of 100."}},
		{name: "full name of 100 runes is fine", method: "POST", path: "/register",
			body:       `{"email":"a@b.co","fullName":"` + strings.Repeat("x", 100) + `","password":"secret1","confirmPassword":"secret1"}`,
			wantStatus: 204},
		{name: "password too short", method: "POST", path: "/register",
			body:       `{"email":"a@b.co","fullName":"Ann","password":"abc","confirmPassword":"abc"}`,
			wantStatus: 422, wantFields: map[string]string{"password": "The field Password must be a string with a minimum length of 6 and a maximum length of 100."}},
		{name: "passwords differ: msg_ override", method: "POST", path: "/register",
			body:       `{"email":"a@b.co","fullName":"Ann","password":"secret1","confirmPassword":"secret2"}`,
			wantStatus: 422, wantFields: map[string]string{"confirmPassword": "The passwords don't match."}},
		{name: "eqfield default wording uses both display names", method: "POST", path: "/compare", body: `{"a":"x","b":"y"}`,
			wantStatus: 422, wantFields: map[string]string{"b": "'Repeat value' and 'Value' do not match."}},
		{name: "nested field key", method: "POST", path: "/register",
			body:       `{"email":"a@b.co","fullName":"Ann","password":"secret1","confirmPassword":"secret1","items":[{"quantity":1},{"quantity":0}]}`,
			wantStatus: 422, wantFields: map[string]string{"items[1].quantity": "The field Quantity must be at least 1."}},

		// JSON: our bug → 500
		{name: "dst not a pointer", method: "POST", path: "/not-a-pointer", body: `{"a":"x","b":"x"}`,
			wantStatus: 500, wantCode: "internal"},

		// Query
		{name: "query ok", method: "GET", path: "/query?categoryId=3&page=2&status=Shipped", wantStatus: 204},
		{name: "query not an int", method: "GET", path: "/query?categoryId=abc",
			wantStatus: 400, wantCode: "bad_request", wantMessage: "The request contains a value that is not valid."},
		{name: "query int overflow", method: "GET", path: "/query?categoryId=99999999999",
			wantStatus: 400, wantCode: "bad_request"},
		{name: "query below min", method: "GET", path: "/query?page=0",
			wantStatus: 204}, // omitempty: 0 is "not sent"
		{name: "query above max: both bounds in one sentence", method: "GET", path: "/query?page=51",
			wantStatus: 422, wantFields: map[string]string{"page": "The field Page must be between 1 and 50."}},
		{name: "query oneof", method: "GET", path: "/query?status=Lost",
			wantStatus: 422, wantFields: map[string]string{"status": "The field Status must be one of: Pending, Shipped."}},

		// URI
		{name: "uri ok", method: "GET", path: "/items/7", wantStatus: 204},
		{name: "uri not an int", method: "GET", path: "/items/abc", wantStatus: 400, wantCode: "bad_request"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newBindEngine(t)
			var body io.Reader
			if tt.method == http.MethodPost {
				body = strings.NewReader(tt.body)
			}
			rec := serve(r, tt.method, tt.path, body, map[string]string{"Content-Type": "application/json"})
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if tt.wantStatus == http.StatusNoContent {
				return
			}
			env := decodeEnvelope(t, rec.Body.Bytes())
			if tt.wantCode != "" && env.Error.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", env.Error.Code, tt.wantCode)
			}
			if tt.wantMessage != "" && env.Error.Message != tt.wantMessage {
				t.Errorf("message = %q, want %q", env.Error.Message, tt.wantMessage)
			}
			if tt.wantFields != nil && !equalFields(env.Error.Fields, tt.wantFields) {
				t.Errorf("fields = %q, want %q", env.Error.Fields, tt.wantFields)
			}
		})
	}
}

// A request with no body at all (nil, not empty) is the same 400 as an empty one.
func TestBindJSON_NoBody(t *testing.T) {
	t.Parallel()
	rec := serve(newBindEngine(t), http.MethodPost, "/register", nil, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if env := decodeEnvelope(t, rec.Body.Bytes()); env.Error.Message != "The request body is empty." {
		t.Errorf("message = %q", env.Error.Message)
	}
}

func TestWireName(t *testing.T) {
	t.Parallel()
	type s struct {
		J  int `json:"j,omitempty" form:"f"`
		F  int `form:"f"`
		U  int `uri:"u"`
		D  int `json:"-" form:"f"`
		No int
	}
	want := map[string]string{"J": "j", "F": "f", "U": "u", "D": "", "No": ""}
	typ := reflect.TypeFor[s]()
	for i := range typ.NumField() {
		f := typ.Field(i)
		if got := wireName(f); got != want[f.Name] {
			t.Errorf("wireName(%s) = %q, want %q", f.Name, got, want[f.Name])
		}
	}
}

func equalFields(got, want map[string]string) bool {
	if len(got) != len(want) {
		return false
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}

func TestRangeMessage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		kind reflect.Kind
		tag  string
		want string
	}{
		{reflect.String, "required,max=100", "The field X must be a string with a maximum length of 100."},
		{reflect.String, "min=6", "The field X must be a string with a minimum length of 6."},
		{reflect.String, "required,min=6,max=100", "The field X must be a string with a minimum length of 6 and a maximum length of 100."},
		{reflect.Int32, "gte=1", "The field X must be at least 1."},
		{reflect.Int32, "lte=9", "The field X must be at most 9."},
		{reflect.Int, "min=1,max=50", "The field X must be between 1 and 50."},
	}
	for _, tt := range tests {
		if got := rangeMessage("X", tt.kind, tt.tag); got != tt.want {
			t.Errorf("rangeMessage(%s, %q) = %q, want %q", tt.kind, tt.tag, got, tt.want)
		}
	}
}
