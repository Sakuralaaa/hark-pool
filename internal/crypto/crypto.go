package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// KeyRing manages the auto-generated 32-byte master key and domain-separated subkeys.
type KeyRing struct {
	masterKey []byte
	cookieKey []byte
	signKey   []byte
}

// LoadOrCreate loads an existing 32-byte key from keyPath or generates one with 0600 permissions.
func LoadOrCreate(keyPath string) (*KeyRing, error) {
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		return nil, fmt.Errorf("create key dir: %w", err)
	}
	var master []byte
	raw, err := os.ReadFile(keyPath)
	if err == nil {
		decoded, decErr := hex.DecodeString(string(trimSpace(raw)))
		if decErr == nil && len(decoded) == 32 {
			master = decoded
		} else if len(raw) == 32 {
			master = raw
		} else {
			return nil, errors.New("master key file has invalid length")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		master = make([]byte, 32)
		if _, rerr := io.ReadFull(rand.Reader, master); rerr != nil {
			return nil, fmt.Errorf("generate master key: %w", rerr)
		}
		tmp := keyPath + ".tmp"
		hexKey := []byte(hex.EncodeToString(master) + "\n")
		if werr := os.WriteFile(tmp, hexKey, 0o600); werr != nil {
			return nil, fmt.Errorf("write master key: %w", werr)
		}
		if cerr := os.Chmod(tmp, 0o600); cerr != nil {
			_ = os.Remove(tmp)
			return nil, fmt.Errorf("chmod master key: %w", cerr)
		}
		if rerr := os.Rename(tmp, keyPath); rerr != nil {
			_ = os.Remove(tmp)
			return nil, fmt.Errorf("rename master key: %w", rerr)
		}
	} else {
		return nil, fmt.Errorf("read master key: %w", err)
	}

	return &KeyRing{
		masterKey: master,
		cookieKey: deriveSubkey(master, "hark-pool:cookie-aes-256-gcm"),
		signKey:   deriveSubkey(master, "hark-pool:file-url-hmac"),
	}, nil
}

func trimSpace(b []byte) []byte {
	start, end := 0, len(b)
	for start < end && (b[start] == ' ' || b[start] == '\n' || b[start] == '\r' || b[start] == '\t') {
		start++
	}
	for end > start && (b[end-1] == ' ' || b[end-1] == '\n' || b[end-1] == '\r' || b[end-1] == '\t') {
		end--
	}
	return b[start:end]
}

func deriveSubkey(master []byte, label string) []byte {
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte(label))
	return mac.Sum(nil)
}

// EncryptCookie encrypts plaintext cookie data using AES-256-GCM.
func (k *KeyRing) EncryptCookie(plaintext []byte) (ciphertext, nonce []byte, err error) {
	block, err := aes.NewCipher(k.cookieKey)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, err
	}
	ciphertext = gcm.Seal(nil, nonce, plaintext, nil)
	return ciphertext, nonce, nil
}

// DecryptCookie decrypts AES-256-GCM cookie data.
func (k *KeyRing) DecryptCookie(ciphertext, nonce []byte) ([]byte, error) {
	block, err := aes.NewCipher(k.cookieKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("invalid nonce length")
	}
	return gcm.Open(nil, nonce, ciphertext, nil)
}

// SignFileURL creates a short-lived HMAC signature for downloading fileID before expUnix.
func (k *KeyRing) SignFileURL(fileID string, expUnix int64) string {
	mac := hmac.New(sha256.New, k.signKey)
	mac.Write([]byte(fileID))
	mac.Write([]byte(":"))
	mac.Write([]byte(strconv.FormatInt(expUnix, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyFileURL validates a signed file download token and checks expiry.
func (k *KeyRing) VerifyFileURL(fileID string, expStr, sig string) bool {
	if fileID == "" || expStr == "" || sig == "" {
		return false
	}
	expUnix, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > expUnix {
		return false
	}
	expected := k.SignFileURL(fileID, expUnix)
	return hmac.Equal([]byte(expected), []byte(sig))
}

// SHA256Hex returns the hex-encoded SHA-256 digest of s.
func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// RandomHex returns n random bytes encoded as 2*n hex characters.
func RandomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
