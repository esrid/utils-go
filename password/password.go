// Package password hashes and verifies passwords using Argon2id.
// This package uses the PHC string format to store algorithm parameters.
package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	memoryKiB        = 19 * 1024 // OWASP minimum as of December 2026.
	iterations       = 2
	parallelism      = 1
	saltBytes        = 16
	keyBytes         = 32
	maxPasswordBytes = 4096 // Bound input length to avoid resource abuse.
)

var (
	ErrInvalidPassword = errors.New("password: password must be 1..4096 bytes")
	ErrInvalidHash     = errors.New("password: invalid Argon2id hash")
)

type parameters struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
}

// Hash returns an encoded Argon2id PHC hash. Store the returned string, not the password.
func Hash(plaintext string) (string, error) {
	if len(plaintext) == 0 || len(plaintext) > maxPasswordBytes {
		return "", ErrInvalidPassword
	}

	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("password: generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(plaintext), salt, iterations, memoryKiB, parallelism, keyBytes)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, memoryKiB, iterations, parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify returns false for a wrong password, and an error for a malformed stored hash.
// Do not return distinct 'account not found' / 'bad password' messages to clients.
func Verify(plaintext, encoded string) (bool, error) {
	if len(plaintext) == 0 || len(plaintext) > maxPasswordBytes {
		return false, ErrInvalidPassword
	}
	p, salt, expected, err := parse(encoded)
	if err != nil {
		return false, err
	}
	derived := argon2.IDKey([]byte(plaintext), salt, p.iterations, p.memory, p.parallelism, uint32(len(expected)))
	return subtle.ConstantTimeCompare(derived, expected) == 1, nil
}

// NeedsRehash reports whether the encoded hash should be replaced using current parameters.
// Call after a successful password verification.
func NeedsRehash(encoded string) (bool, error) {
	p, salt, expected, err := parse(encoded)
	if err != nil {
		return false, err
	}
	return p.memory != memoryKiB || p.iterations != iterations ||
		p.parallelism != parallelism || len(salt) != saltBytes ||
		len(expected) != keyBytes, nil
}

// parse caps attacker-controlled PHC costs to prevent arbitrary memory/CPU allocation.
func parse(encoded string) (parameters, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(encoded) > 512 || len(parts) != 6 || parts[0] != "" ||
		parts[1] != "argon2id" || parts[2] != "v=19" {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	var p parameters
	costs := strings.Split(parts[3], ",")
	if len(costs) != 3 {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	mCost, okM := strings.CutPrefix(costs[0], "m=")
	tCost, okT := strings.CutPrefix(costs[1], "t=")
	pCost, okP := strings.CutPrefix(costs[2], "p=")
	if !okM || !okT || !okP {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	m, e1 := strconv.ParseUint(mCost, 10, 32)
	t, e2 := strconv.ParseUint(tCost, 10, 32)
	threads, e3 := strconv.ParseUint(pCost, 10, 8)
	if e1 != nil || e2 != nil || e3 != nil || m < 8*threads ||
		m < 8 || m > 256*1024 || t < 1 || t > 10 || threads < 1 || threads > 8 {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	p = parameters{uint32(m), uint32(t), uint8(threads)}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 16 || len(salt) > 64 {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	hash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(hash) < 16 || len(hash) > 64 {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	return p, salt, hash, nil
}
