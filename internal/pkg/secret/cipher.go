// Package secret 提供敏感凭据的对称加解密能力。
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

const cipherPrefix = "v1:"

var (
	// ErrInvalidCiphertext 表示密文格式无效或完整性校验失败。
	ErrInvalidCiphertext = errors.New("invalid ciphertext")
)

// Cipher 封装 AES-256-GCM 凭据加解密器。
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher 使用任意长度的密钥材料派生 32 字节 AES-256 密钥并创建加解密器。
func NewCipher(keyMaterial string) (*Cipher, error) {
	sum := sha256.Sum256([]byte("ai-gateway:provider-oauth:v1:" + keyMaterial))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Cipher{aead: aead}, nil
}

// Encrypt 使用随机 nonce 加密明文字符串。空字符串返回空字符串。
func (c *Cipher) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return cipherPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt 解密并校验由 Encrypt 生成的密文。空字符串返回空字符串。
func (c *Cipher) Decrypt(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, ok := strings.CutPrefix(encoded, cipherPrefix)
	if !ok {
		return "", ErrInvalidCiphertext
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", ErrInvalidCiphertext
	}
	nonceSize := c.aead.NonceSize()
	if len(data) < nonceSize+c.aead.Overhead() {
		return "", ErrInvalidCiphertext
	}
	plaintext, err := c.aead.Open(nil, data[:nonceSize], data[nonceSize:], nil)
	if err != nil {
		return "", ErrInvalidCiphertext
	}
	return string(plaintext), nil
}
