// Package identity is the user service: registration, sign-in, profiles and password hashing.
package identity

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Passwords are stored as argon2id PHC strings:
//
//	$argon2id$v=19$m=65536,t=3,p=4$<salt, base64 no padding>$<key, base64 no padding>
//
// The parameters travel with every hash, so VerifyPassword can check old hashes after the
// defaults below are raised.

// argonParams are the argon2id cost parameters. memory is in KiB.
type argonParams struct {
	memory  uint32
	time    uint32
	threads uint8
}

// Defaults: the second recommended option of RFC 9106 §4 (64 MiB, 3 passes, 4 lanes),
// a 16-byte salt and a 32-byte key.
var defaultParams = argonParams{memory: 64 * 1024, time: 3, threads: 4}

const (
	saltLen = 16
	keyLen  = 32
)

// Upper bounds for parameters read back from a stored hash. A hash is data from the database;
// without these, a tampered row like m=4294967295 would make one login allocate 4 TiB.
const (
	maxMemory  = 256 * 1024 // 256 MiB
	maxTime    = 10
	maxThreads = 16
	minSaltLen = 8
	maxSaltLen = 64
	minKeyLen  = 16
	maxKeyLen  = 64
)

// ErrInvalidHash means a stored hash is not an argon2id PHC string we accept.
var ErrInvalidHash = errors.New("identity: invalid password hash")

// HashPassword returns the argon2id PHC string for password, with a fresh random salt.
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	return encodeHash(defaultParams, salt, derive(password, salt, defaultParams, keyLen)), nil
}

// VerifyPassword reports whether password matches encoded. A wrong password is (false, nil);
// a hash that can't be parsed or is out of bounds is (false, error wrapping ErrInvalidHash).
func VerifyPassword(password, encoded string) (bool, error) {
	p, salt, want, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}
	got := derive(password, salt, p, uint32(len(want)))
	// Constant time: the comparison doesn't leak how many leading bytes matched.
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// NewSecurityStamp returns a random stamp: 20 bytes in base32, like ASP.NET Core Identity.
// It is stored on the user and changes when credentials change, which invalidates old cookies.
func NewSecurityStamp() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate security stamp: %w", err)
	}
	return base32.StdEncoding.EncodeToString(b), nil // 20 bytes = 32 chars, no padding
}

func derive(password string, salt []byte, p argonParams, n uint32) []byte {
	return argon2.IDKey([]byte(password), salt, p.time, p.memory, p.threads, n)
}

func encodeHash(p argonParams, salt, key []byte) string {
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.memory, p.time, p.threads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

// decodeHash parses a PHC string strictly: exact field order, no extra fields, every number
// and length inside the bounds above.
func decodeHash(encoded string) (argonParams, []byte, []byte, error) {
	var p argonParams
	invalid := func(why string) (argonParams, []byte, []byte, error) {
		return argonParams{}, nil, nil, fmt.Errorf("%w: %s", ErrInvalidHash, why)
	}

	// "$argon2id$v=19$m=..,t=..,p=..$salt$key" splits into 6 parts, the first one empty.
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" {
		return invalid("wrong number of fields")
	}
	if parts[1] != "argon2id" {
		return invalid("unsupported algorithm " + strconv.Quote(parts[1]))
	}
	if parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return invalid("unsupported version " + strconv.Quote(parts[2]))
	}

	kv := strings.Split(parts[3], ",")
	if len(kv) != 3 {
		return invalid("parameters must be m,t,p")
	}
	m, err1 := parseParam(kv[0], "m=", 32)
	t, err2 := parseParam(kv[1], "t=", 32)
	th, err3 := parseParam(kv[2], "p=", 8)
	if err := errors.Join(err1, err2, err3); err != nil {
		return invalid(err.Error())
	}
	p = argonParams{memory: uint32(m), time: uint32(t), threads: uint8(th)}
	switch {
	case p.time < 1 || p.time > maxTime:
		return invalid("t out of range")
	case p.threads < 1 || p.threads > maxThreads:
		return invalid("p out of range")
	case p.memory < 8*uint32(p.threads) || p.memory > maxMemory: // argon2 needs m >= 8*p
		return invalid("m out of range")
	}

	salt, err := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil || len(salt) < minSaltLen || len(salt) > maxSaltLen {
		return invalid("bad salt")
	}
	key, err := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil || len(key) < minKeyLen || len(key) > maxKeyLen {
		return invalid("bad key")
	}
	return p, salt, key, nil
}

// parseParam reads "<prefix><decimal>" into an unsigned integer of the given bit size.
func parseParam(s, prefix string, bits int) (uint64, error) {
	v, ok := strings.CutPrefix(s, prefix)
	if !ok {
		return 0, fmt.Errorf("expected %s", prefix)
	}
	n, err := strconv.ParseUint(v, 10, bits)
	if err != nil {
		return 0, fmt.Errorf("bad %s value", prefix)
	}
	return n, nil
}
