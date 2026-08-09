package epay

import (
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"sort"
	"strings"
)

// Sign implements the common EPay/易支付 MD5 protocol. Empty values and the
// sign/sign_type fields are excluded, keys are sorted in ASCII order, and the
// merchant key is appended directly to the canonical query string.
func Sign(values map[string]string, merchantKey string) string {
	keys := make([]string, 0, len(values))
	for key, value := range values {
		if key == "sign" || key == "sign_type" || value == "" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+values[key])
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + merchantKey))
	return hex.EncodeToString(sum[:])
}

func Verify(values map[string]string, merchantKey string) bool {
	provided := strings.ToLower(strings.TrimSpace(values["sign"]))
	expected := Sign(values, merchantKey)
	if len(provided) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}
