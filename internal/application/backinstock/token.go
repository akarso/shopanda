package backinstock

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Token purposes. A confirm token expires; an unsubscribe token does not
// (it sits in an email that may be read much later).
const (
	purposeConfirm     = "c"
	purposeUnsubscribe = "u"
)

// ConfirmTokenTTL is how long a guest has to click the confirmation link.
const ConfirmTokenTTL = 48 * time.Hour

var errBadToken = errors.New("back in stock: invalid or expired link")

// tokenSigner signs "subscriptionID.purpose.expiryUnix" with HMAC-SHA256.
type tokenSigner struct {
	key []byte
}

func newTokenSigner(secret string) tokenSigner {
	return tokenSigner{key: []byte("shopanda-back-in-stock:" + secret)}
}

func (s tokenSigner) sign(subID, purpose string, exp time.Time) string {
	expUnix := int64(0)
	if !exp.IsZero() {
		expUnix = exp.Unix()
	}
	payload := subID + "." + purpose + "." + strconv.FormatInt(expUnix, 10)
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// verify returns the subscription id of a valid token for purpose.
func (s tokenSigner) verify(token, purpose string, now time.Time) (string, error) {
	parts := strings.SplitN(strings.TrimSpace(token), ".", 2)
	if len(parts) != 2 {
		return "", errBadToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", errBadToken
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", errBadToken
	}
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write(raw)
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return "", errBadToken
	}
	fields := strings.Split(string(raw), ".")
	if len(fields) != 3 || fields[1] != purpose || fields[0] == "" {
		return "", errBadToken
	}
	exp, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		return "", errBadToken
	}
	if exp != 0 && now.Unix() > exp {
		return "", errBadToken
	}
	return fields[0], nil
}
