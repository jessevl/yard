// @file token_test.go
// @description Yard's sign-in tokens are the bytes every deployed app expects: the golden vector made by Yard's own signing code before it moved to Frameer's suitetoken (Yard f2f0a2b), the same vector as the kit's suitetoken_test.go. A change to the labels, the header, the claim order or escaping, or the encoding fails here, in Yard, and not only in the kit.
package suite

import (
	"testing"

	"github.com/jessevl/frameer/go/suitetoken"
)

func TestSignedTokenBytesAreUnchanged(t *testing.T) {
	const (
		secret = "8f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0"
		push   = "6742884e4189bbe47f99209980643eef356fd4dbeec0c4a692282ed3ba95f736"
		token  = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpc3MiOiJodHRwczovL3lhcmQuZXhhbXBsZSIsImF1ZCI6ImRyaWZ0Iiwic3ViIjoidV84ZjNLLTJhIiwiaWF0IjoxNzY1ODQzMjAwLCJleHAiOjE3NjU4NDMzMjAsIm5vbmNlIjoibjBuY2V-ISIsImp0aSI6IkFBRUNBd1FGQmdjSUNRb0xEQTBPRHciLCJuYW1lIjoiw4VzYSBcdTAwM2PDllx1MDAzZSBcdTAwMjYgXCJRXCIiLCJlbWFpbCI6ImFzYUBleGFtcGxlLmNvbSIsInJvbGUiOiJtZW1iZXIifQ.DeoOCeZPHNdFvKzCZl48VTWW9uq2Slja3cRJYKnDljs"
	)
	keys, err := suitetoken.Derive(secret)
	if err != nil {
		t.Fatal(err)
	}
	if keys.Push != push {
		t.Errorf("push key = %s", keys.Push)
	}
	got, err := suitetoken.Sign(suitetoken.Claims{Iss: "https://yard.example", Aud: "drift", Sub: "u_8f3K-2a", Iat: 1765843200, Exp: 1765843320,
		Nonce: "n0nce~!", Jti: "AAECAwQFBgcICQoLDA0ODw", Name: "Åsa <Ö> & \"Q\"", Email: "asa@example.com", Role: "member"}, keys.Signin)
	if err != nil || got != token {
		t.Errorf("token = %s, %v\nwant    %s", got, err, token)
	}
}
