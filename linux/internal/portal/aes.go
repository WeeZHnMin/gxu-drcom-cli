package portal

import (
	"bytes"
	"crypto/aes"
	"encoding/base64"
	"encoding/json"
)

// DefaultKey 与 portal 页面 page.js 中 util.aes_en 的默认 key 一致。
const DefaultKey = "5c1d5ad4dea0e8dd"

// AESEncrypt 对齐 page.js util.aes_en / scripts/drcom.mjs aesEncrypt：
// AES-128-ECB + PKCS#7 padding，结果做标准 base64。
func AESEncrypt(plain, key string) (string, error) {
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", err
	}
	bs := block.BlockSize()
	pad := bs - len(plain)%bs
	padded := make([]byte, 0, len(plain)+pad)
	padded = append(padded, plain...)
	padded = append(padded, bytes.Repeat([]byte{byte(pad)}, pad)...)

	out := make([]byte, len(padded))
	for i := 0; i < len(padded); i += bs {
		block.Encrypt(out[i:i+bs], padded[i:i+bs])
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

// marshalJSON 模拟 JS 的 JSON.stringify：
// 不转义 < > &（Go 默认会转义），字段顺序由 struct 定义顺序决定。
func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
