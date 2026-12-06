package channel

import (
	"bytes"
	"cmp"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func parseFeishuSendResponse(body []byte, action string) (string, error) {
	if err := checkFeishuAPIResponse(body, action); err != nil {
		return "", err
	}
	var resp struct {
		Data struct {
			MessageID string `json:"message_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &resp)
	return strings.TrimSpace(resp.Data.MessageID), nil
}

func checkFeishuAPIResponse(body []byte, action string) error {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil
	}
	var resp struct {
		Code       int    `json:"code"`
		Msg        string `json:"msg"`
		StatusCode int    `json:"StatusCode"`
		StatusMsg  string `json:"StatusMessage"`
	}
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		// Non-JSON 2xx responses (e.g., proxy/mock OK) are treated as success.
		return nil
	}
	if resp.Code != 0 {
		return classifyFeishuCode(resp.Code, resp.Msg, action)
	}
	if resp.StatusCode != 0 {
		return classifyFeishuCode(resp.StatusCode, resp.StatusMsg, action)
	}
	return nil
}

func classifyFeishuCode(code int, msg, action string) error {
	err := fmt.Errorf("%s failed (code=%d): %s", action, code, strings.TrimSpace(msg))
	// Rate limit / transient server error codes remain retryable.
	switch code {
	case 99991400, 11232, 99991403:
		return err
	}
	// Known invalid credentials, invalid token, bad params, or webhook signature errors are permanent.
	switch {
	case code == 19021 || code == 19022 || code == 19024:
		return NewNonRetryableError(action, 0, err)
	case code >= 10000 && code < 20000:
		return NewNonRetryableError(action, 0, err)
	case code >= 230000 && code < 231000:
		return NewNonRetryableError(action, 0, err)
	case code == 99991663 || code == 99991668 || code == 99991672:
		return NewNonRetryableError(action, 0, err)
	default:
		return err
	}
}

func verifyFeishuToken(expected, provided string) error {
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return nil
	}
	provided = strings.TrimSpace(provided)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
		return ErrInvalidVerificationToken
	}
	return nil
}

func verifyFeishuSignature(encryptKey string, headers http.Header, rawBody []byte) error {
	key := strings.TrimSpace(encryptKey)
	if key == "" || headers == nil {
		return nil
	}
	sig := strings.TrimSpace(headers.Get("X-Lark-Signature"))
	if sig == "" {
		return nil
	}
	ts := headers.Get("X-Lark-Request-Timestamp")
	nonce := headers.Get("X-Lark-Request-Nonce")
	sum := sha256.Sum256([]byte(ts + nonce + key + string(rawBody)))
	expected := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(sig)), []byte(expected)) != 1 {
		return ErrInvalidVerificationToken
	}
	return nil
}

func decryptFeishuEvent(encryptKey, encrypted string) ([]byte, error) {
	cipherRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encrypted))
	if err != nil {
		return nil, fmt.Errorf("base64 decode: %w", err)
	}
	if len(cipherRaw) < aes.BlockSize || len(cipherRaw)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext block length")
	}
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	iv := cipherRaw[:aes.BlockSize]
	ciphertext := cipherRaw[aes.BlockSize:]
	if len(ciphertext) == 0 {
		return nil, errors.New("empty ciphertext body")
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)
	return pkcs7Unpad(plain, aes.BlockSize)
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errors.New("invalid padded length")
	}
	padLen := int(data[len(data)-1])
	if padLen == 0 || padLen > blockSize || padLen > len(data) {
		return nil, errors.New("invalid padding byte")
	}
	for _, b := range data[len(data)-padLen:] {
		if int(b) != padLen {
			return nil, errors.New("corrupt padding bytes")
		}
	}
	return data[:len(data)-padLen], nil
}

var feishuMentionPlaceholderRegexp = regexp.MustCompile(`@_user_\d+\s*`)

func parseFeishuMessageContent(msgType, rawContent string, mentions []feishuMention) (text, fileKey, fileName, normalizedType string) {
	normType := strings.ToLower(strings.TrimSpace(msgType))
	if normType == "" {
		normType = "text"
	}
	trimmed := strings.TrimSpace(rawContent)
	if trimmed == "" {
		return "", "", "", normType
	}

	switch normType {
	case "image":
		var imgObj struct {
			ImageKey string `json:"image_key"`
		}
		if json.Unmarshal([]byte(trimmed), &imgObj) == nil && strings.TrimSpace(imgObj.ImageKey) != "" {
			key := strings.TrimSpace(imgObj.ImageKey)
			return "[图片]", key, key + ".png", "image"
		}
	case "file":
		var fileObj struct {
			FileKey  string `json:"file_key"`
			FileName string `json:"file_name"`
		}
		if json.Unmarshal([]byte(trimmed), &fileObj) == nil && strings.TrimSpace(fileObj.FileKey) != "" {
			key := strings.TrimSpace(fileObj.FileKey)
			name := cmp.Or(strings.TrimSpace(fileObj.FileName), key)
			return "[文件: " + name + "]", key, name, "file"
		}
	case "post":
		txt, imgKey := extractFeishuPostContent(trimmed)
		txt = stripFeishuMentions(txt, mentions)
		if imgKey != "" {
			if txt == "" {
				txt = "[图文消息]"
			}
			return txt, imgKey, imgKey + ".png", "post"
		}
		if txt != "" {
			return txt, "", "", "post"
		}
	default:
		var textObj struct {
			Text string `json:"text"`
		}
		if json.Unmarshal([]byte(trimmed), &textObj) == nil && strings.TrimSpace(textObj.Text) != "" {
			return stripFeishuMentions(textObj.Text, mentions), "", "", normType
		}
	}

	return stripFeishuMentions(trimmed, mentions), "", "", normType
}

func extractFeishuPostContent(rawContent string) (string, string) {
	var rawMap map[string]any
	if err := json.Unmarshal([]byte(rawContent), &rawMap); err != nil {
		return "", ""
	}
	var root map[string]any
	if _, hasContent := rawMap["content"]; hasContent {
		root = rawMap
	} else {
		for _, v := range rawMap {
			if localized, ok := v.(map[string]any); ok {
				root = localized
				break
			}
		}
	}
	if root == nil {
		return "", ""
	}
	var lines []string
	var firstImageKey string
	if title, _ := root["title"].(string); strings.TrimSpace(title) != "" {
		lines = append(lines, strings.TrimSpace(title))
	}
	if rows, ok := root["content"].([]any); ok {
		for _, r := range rows {
			elems, ok := r.([]any)
			if !ok {
				continue
			}
			var lineBuf strings.Builder
			for _, elem := range elems {
				m, ok := elem.(map[string]any)
				if !ok {
					continue
				}
				tag, _ := m["tag"].(string)
				switch tag {
				case "text", "a":
					if t, _ := m["text"].(string); t != "" {
						lineBuf.WriteString(t)
					}
				case "img":
					if firstImageKey == "" {
						if k, _ := m["image_key"].(string); strings.TrimSpace(k) != "" {
							firstImageKey = strings.TrimSpace(k)
						}
					}
				case "media":
					if firstImageKey == "" {
						if k, _ := m["file_key"].(string); strings.TrimSpace(k) != "" {
							firstImageKey = strings.TrimSpace(k)
						}
					}
				}
			}
			if line := strings.TrimSpace(lineBuf.String()); line != "" {
				lines = append(lines, line)
			}
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n")), firstImageKey
}

func stripFeishuMentions(text string, mentions []feishuMention) string {
	out := text
	for _, m := range mentions {
		if key := strings.TrimSpace(m.Key); key != "" {
			out = strings.ReplaceAll(out, key+" ", "")
			out = strings.ReplaceAll(out, key, "")
		}
	}
	out = feishuMentionPlaceholderRegexp.ReplaceAllString(out, "")
	return strings.TrimSpace(out)
}

func parseFeishuTimestamp(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Now().UTC()
	}
	val, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || val <= 0 {
		return time.Now().UTC()
	}
	// Feishu v2 create_time is epoch milliseconds (13 digits); accept seconds too.
	if val >= 1_000_000_000_000 {
		return time.UnixMilli(val).UTC()
	}
	return time.Unix(val, 0).UTC()
}
