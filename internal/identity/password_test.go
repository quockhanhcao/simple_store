package identity

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestHashAndVerify(t *testing.T) {
	hash, err := HashPassword("Demo123!")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Fatalf("unexpected hash format: %s", hash)
	}

	tests := []struct {
		name     string
		password string
		want     bool
	}{
		{"correct password", "Demo123!", true},
		{"wrong password", "Demo123?", false},
		{"different case", "demo123!", false},
		{"empty password", "", false},
		{"correct password with trailing space", "Demo123! ", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, err := VerifyPassword(tt.password, hash)
			if err != nil {
				t.Fatalf("VerifyPassword: %v", err)
			}
			if ok != tt.want {
				t.Errorf("VerifyPassword(%q) = %v, want %v", tt.password, ok, tt.want)
			}
		})
	}
}

func TestHashUsesRandomSalt(t *testing.T) {
	a, err := HashPassword("same password")
	if err != nil {
		t.Fatal(err)
	}
	b, err := HashPassword("same password")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("two hashes of the same password are equal: the salt is not random")
	}
}

// Verify must use the parameters stored in the hash, not the current defaults,
// so hashes made before the defaults were raised still verify.
func TestVerifyReadsParamsFromHash(t *testing.T) {
	cheap := argonParams{memory: 1024, time: 1, threads: 1}
	salt := []byte("0123456789abcdef")
	hash := encodeHash(cheap, salt, derive("secret1", salt, cheap, keyLen))

	ok, err := VerifyPassword("secret1", hash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword = %v, %v; want true, nil", ok, err)
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	salt := base64.RawStdEncoding.EncodeToString([]byte("0123456789abcdef"))
	key := base64.RawStdEncoding.EncodeToString(make([]byte, 32))
	ok := func(params string) string { return "$argon2id$v=19$" + params + "$" + salt + "$" + key }

	tests := []struct {
		name string
		hash string
	}{
		{"empty", ""},
		{"not phc", "AQAAAAIAAYagAAAAEJ"}, // the shape of a C# Identity v3 hash
		{"argon2i variant", "$argon2i$v=19$m=65536,t=3,p=4$" + salt + "$" + key},
		{"argon2d variant", "$argon2d$v=19$m=65536,t=3,p=4$" + salt + "$" + key},
		{"bcrypt", "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"},
		{"old version", "$argon2id$v=16$m=65536,t=3,p=4$" + salt + "$" + key},
		{"missing key", "$argon2id$v=19$m=65536,t=3,p=4$" + salt},
		{"extra field", ok("m=65536,t=3,p=4") + "$extra"},
		{"params out of order", ok("t=3,m=65536,p=4")},
		{"params missing", ok("m=65536,t=3")},
		{"non-numeric param", ok("m=abc,t=3,p=4")},
		{"negative param", ok("m=-1,t=3,p=4")},
		{"oversized m", ok("m=4194304,t=3,p=4")}, // 4 GiB: must be refused before hashing
		{"m overflows uint32", ok("m=4294967296,t=3,p=4")},
		{"oversized t", ok("m=65536,t=1000,p=4")},
		{"zero t", ok("m=65536,t=0,p=4")},
		{"zero p", ok("m=65536,t=3,p=0")},
		{"oversized p", ok("m=65536,t=3,p=255")},
		{"m below 8*p", ok("m=8,t=3,p=4")},
		{"bad salt base64", "$argon2id$v=19$m=65536,t=3,p=4$!!!$" + key},
		{"short salt", "$argon2id$v=19$m=65536,t=3,p=4$" + base64.RawStdEncoding.EncodeToString([]byte("abc")) + "$" + key},
		{"short key", "$argon2id$v=19$m=65536,t=3,p=4$" + salt + "$" + base64.RawStdEncoding.EncodeToString([]byte("abc"))},
		{"padded base64", "$argon2id$v=19$m=65536,t=3,p=4$" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef")) + "$" + key}, // 16 bytes: ends in "=="
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, err := VerifyPassword("Demo123!", tt.hash)
			if ok {
				t.Error("VerifyPassword returned true for a malformed hash")
			}
			if !errors.Is(err, ErrInvalidHash) {
				t.Errorf("err = %v, want ErrInvalidHash", err)
			}
		})
	}
}

func TestNewSecurityStamp(t *testing.T) {
	a, err := NewSecurityStamp()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewSecurityStamp()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 32 || strings.ContainsAny(a, "=") {
		t.Errorf("stamp %q: want 32 base32 chars with no padding", a)
	}
	if a == b {
		t.Error("two stamps are equal")
	}
}
