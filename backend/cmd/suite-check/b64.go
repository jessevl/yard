// @file b64.go
// @description Base64url without padding, for the one token the check builds by hand (alg none).
// Used by: main.go.
package main

import "encoding/base64"

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
