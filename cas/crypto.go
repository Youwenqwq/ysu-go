package cas

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"math/big"
)

const aesChars = "ABCDEFGHJKMNPQRSTWXYZabcdefhijkmnprstwxyz2345678"

func randomAESString(length int) (string, error) {
	out := make([]byte, length)
	max := big.NewInt(int64(len(aesChars)))
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = aesChars[n.Int64()]
	}
	return string(out), nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	padding := blockSize - (len(data) % blockSize)
	padText := bytes.Repeat([]byte{byte(padding)}, padding)
	return append(data, padText...)
}

// EncryptPassword mirrors YSU CAS frontend AES-CBC encryption:
// random 64-char prefix + password, PKCS7-padded, encrypted with salt key and random 16-char IV.
func EncryptPassword(password, salt string) (string, error) {
	key := []byte(salt)
	if len(key) != 16 && len(key) != 24 && len(key) != 32 {
		return "", fmt.Errorf("invalid AES key length %d from pwdEncryptSalt", len(key))
	}
	prefix, err := randomAESString(64)
	if err != nil {
		return "", err
	}
	ivStr, err := randomAESString(16)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	plain := pkcs7Pad([]byte(prefix+password), aes.BlockSize)
	ciphertext := make([]byte, len(plain))
	mode := cipher.NewCBCEncrypter(block, []byte(ivStr))
	mode.CryptBlocks(ciphertext, plain)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}
