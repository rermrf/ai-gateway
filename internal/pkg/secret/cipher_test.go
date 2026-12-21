package secret

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCipherRoundTripAndSecurity(t *testing.T) {
	c, err := NewCipher("test-master-secret")
	require.NoError(t, err)

	encEmpty, err := c.Encrypt("")
	require.NoError(t, err)
	require.Empty(t, encEmpty)

	decEmpty, err := c.Decrypt("")
	require.NoError(t, err)
	require.Empty(t, decEmpty)

	plain := "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.payload.signature"
	enc1, err := c.Encrypt(plain)
	require.NoError(t, err)
	enc2, err := c.Encrypt(plain)
	require.NoError(t, err)
	require.NotEqual(t, enc1, enc2, "random nonce should produce distinct ciphertexts")
	require.NotContains(t, enc1, plain)

	dec, err := c.Decrypt(enc1)
	require.NoError(t, err)
	require.Equal(t, plain, dec)

	// 篡改密文必须失败
	tampered := enc1[:len(enc1)-2] + "AA"
	if tampered == enc1 {
		tampered = enc1[:len(enc1)-2] + "BB"
	}
	_, err = c.Decrypt(tampered)
	require.ErrorIs(t, err, ErrInvalidCiphertext)

	// 缺少版本前缀必须失败
	_, err = c.Decrypt("plain-text-token")
	require.ErrorIs(t, err, ErrInvalidCiphertext)

	// 不同密钥解密必须失败
	other, err := NewCipher("other-master-secret")
	require.NoError(t, err)
	_, err = other.Decrypt(enc1)
	require.ErrorIs(t, err, ErrInvalidCiphertext)
}
