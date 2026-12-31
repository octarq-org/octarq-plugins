package passkey

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"
)

type testVirtualAuthenticator struct {
	credID     []byte
	privKey    *ecdsa.PrivateKey
	userHandle []byte
	signCount  uint32
}

func newTestVirtualAuthenticator(t *testing.T, userHandle []byte) *testVirtualAuthenticator {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ecdsa key: %v", err)
	}
	credID := make([]byte, 32)
	if _, err := rand.Read(credID); err != nil {
		t.Fatalf("generate cred id: %v", err)
	}
	return &testVirtualAuthenticator{
		credID:     credID,
		privKey:    priv,
		userHandle: append([]byte(nil), userHandle...),
		signCount:  1,
	}
}

func cborBytes(b []byte) []byte {
	n := len(b)
	switch {
	case n < 24:
		return append([]byte{byte(0x40 + n)}, b...)
	case n < 256:
		return append([]byte{0x58, byte(n)}, b...)
	default:
		out := make([]byte, 3+n)
		out[0] = 0x59
		binary.BigEndian.PutUint16(out[1:3], uint16(n))
		copy(out[3:], b)
		return out
	}
}

func cborText(s string) []byte {
	b := []byte(s)
	n := len(b)
	if n < 24 {
		return append([]byte{byte(0x60 + n)}, b...)
	}
	return append([]byte{0x78, byte(n)}, b...)
}

func pad32(b []byte) []byte {
	if len(b) >= 32 {
		return b[len(b)-32:]
	}
	out := make([]byte, 32)
	copy(out[32-len(b):], b)
	return out
}

func (a *testVirtualAuthenticator) cosePublicKey() []byte {
	var out []byte
	out = append(out, 0xa5)
	out = append(out, 0x01, 0x02)
	out = append(out, 0x03, 0x26)
	out = append(out, 0x20, 0x01)
	out = append(out, 0x21)
	out = append(out, cborBytes(pad32(a.privKey.PublicKey.X.Bytes()))...)
	out = append(out, 0x22)
	out = append(out, cborBytes(pad32(a.privKey.PublicKey.Y.Bytes()))...)
	return out
}

func (a *testVirtualAuthenticator) createAttestationResponse(t *testing.T, challenge, rpID, origin string) []byte {
	t.Helper()
	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.create",
		"challenge":   challenge,
		"origin":      origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatalf("marshal clientData: %v", err)
	}

	rpHash := sha256.Sum256([]byte(rpID))
	var authData []byte
	authData = append(authData, rpHash[:]...)
	authData = append(authData, 0x45)
	var sc [4]byte
	binary.BigEndian.PutUint32(sc[:], a.signCount)
	authData = append(authData, sc[:]...)
	authData = append(authData, make([]byte, 16)...)
	var idLen [2]byte
	binary.BigEndian.PutUint16(idLen[:], uint16(len(a.credID)))
	authData = append(authData, idLen[:]...)
	authData = append(authData, a.credID...)
	authData = append(authData, a.cosePublicKey()...)

	var attObj []byte
	attObj = append(attObj, 0xa3)
	attObj = append(attObj, cborText("fmt")...)
	attObj = append(attObj, cborText("none")...)
	attObj = append(attObj, cborText("attStmt")...)
	attObj = append(attObj, 0xa0)
	attObj = append(attObj, cborText("authData")...)
	attObj = append(attObj, cborBytes(authData)...)

	credIDB64 := base64.RawURLEncoding.EncodeToString(a.credID)
	payload, err := json.Marshal(map[string]any{
		"id":    credIDB64,
		"rawId": credIDB64,
		"type":  "public-key",
		"response": map[string]any{
			"attestationObject": base64.RawURLEncoding.EncodeToString(attObj),
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"transports":        []string{"internal"},
		},
	})
	if err != nil {
		t.Fatalf("marshal attestation payload: %v", err)
	}
	return payload
}

func (a *testVirtualAuthenticator) createAssertionResponse(t *testing.T, challenge, rpID, origin string) []byte {
	t.Helper()
	a.signCount++
	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.get",
		"challenge":   challenge,
		"origin":      origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatalf("marshal clientData: %v", err)
	}

	rpHash := sha256.Sum256([]byte(rpID))
	var authData []byte
	authData = append(authData, rpHash[:]...)
	authData = append(authData, 0x05)
	var sc [4]byte
	binary.BigEndian.PutUint32(sc[:], a.signCount)
	authData = append(authData, sc[:]...)

	clientHash := sha256.Sum256(clientData)
	signed := make([]byte, 0, len(authData)+len(clientHash))
	signed = append(signed, authData...)
	signed = append(signed, clientHash[:]...)
	digest := sha256.Sum256(signed)

	sig, err := ecdsa.SignASN1(rand.Reader, a.privKey, digest[:])
	if err != nil {
		t.Fatalf("sign assertion: %v", err)
	}

	credIDB64 := base64.RawURLEncoding.EncodeToString(a.credID)
	payload, err := json.Marshal(map[string]any{
		"id":    credIDB64,
		"rawId": credIDB64,
		"type":  "public-key",
		"response": map[string]any{
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authData),
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"signature":         base64.RawURLEncoding.EncodeToString(sig),
			"userHandle":        base64.RawURLEncoding.EncodeToString(a.userHandle),
		},
	})
	if err != nil {
		t.Fatalf("marshal assertion payload: %v", err)
	}
	return payload
}
