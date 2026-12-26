// Package security groups the cryptographic helpers of the application.
package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

// --- Passwords (argon2id) ---------------------------------------------------

const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
)

// hashing limits how many passwords are worked on at once. Each one takes 19 MB, so
// a burst of logins waits in line instead of using up the memory of the server.
var hashing = make(chan struct{}, max(2, runtime.GOMAXPROCS(0)))

func derive(password, salt []byte, time, memory uint32, threads uint8, size uint32) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey(password, salt, time, memory, threads, size)
}

func HashPassword(password string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key := derive([]byte(password), salt, argonTime, argonMemory, argonThreads, 32)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads, enc.EncodeToString(salt), enc.EncodeToString(key))
}

func VerifyPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derive([]byte(password), salt, t, m, p, uint32(len(want))), want) == 1
}

// --- Tokens -----------------------------------------------------------------

// Token returns a random URL-safe token with n bytes of entropy.
func Token(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// Code returns a human-friendly random code such as "K7QF-2MXP-9TRA".
func Code(groups, size int) string {
	b := make([]byte, groups*size)
	_, _ = rand.Read(b)
	var s strings.Builder
	for i, v := range b {
		if i > 0 && i%size == 0 {
			s.WriteByte('-')
		}
		s.WriteByte(codeAlphabet[int(v)%len(codeAlphabet)])
	}
	return s.String()
}

// Hash is used for high-entropy tokens that are only compared, never displayed.
func Hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func HMAC(key, data string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(data))
	return hex.EncodeToString(m.Sum(nil))
}

// --- Keyring: encryption and signed URLs --------------------------------------

// Keyring derives independent keys from the application secret.
type Keyring struct {
	aead    cipher.AEAD
	signKey string
}

func NewKeyring(secret string) (*Keyring, error) {
	enc, err := hkdf.Key(sha256.New, []byte(secret), nil, "gotreon/encrypt", 32)
	if err != nil {
		return nil, err
	}
	sign, err := hkdf.Key(sha256.New, []byte(secret), nil, "gotreon/sign", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(enc)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Keyring{aead: aead, signKey: string(sign)}, nil
}

func (k *Keyring) Encrypt(plain string) string {
	nonce := make([]byte, k.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return base64.RawStdEncoding.EncodeToString(k.aead.Seal(nonce, nonce, []byte(plain), nil))
}

func (k *Keyring) Decrypt(enc string) (string, error) {
	raw, err := base64.RawStdEncoding.DecodeString(enc)
	if err != nil || len(raw) < k.aead.NonceSize() {
		return "", errors.New("invalid ciphertext")
	}
	n := k.aead.NonceSize()
	out, err := k.aead.Open(nil, raw[:n], raw[n:], nil)
	return string(out), err
}

// Sign returns "expiry.signature" for a subject.
func (k *Keyring) Sign(subject string, ttl time.Duration) string {
	exp := strconv.FormatInt(time.Now().Add(ttl).Unix(), 10)
	return exp + "." + HMAC(k.signKey, subject+"|"+exp)
}

func (k *Keyring) Verify(subject, signature string) bool {
	exp, mac, ok := strings.Cut(signature, ".")
	ts, err := strconv.ParseInt(exp, 10, 64)
	return ok && err == nil && time.Now().Unix() < ts &&
		subtle.ConstantTimeCompare([]byte(mac), []byte(HMAC(k.signKey, subject+"|"+exp))) == 1
}
