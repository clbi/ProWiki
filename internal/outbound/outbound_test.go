package outbound

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPrivateAddressesAreRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	_, err := (&Sender{}).client().Post(srv.URL, "application/json", nil)
	if err == nil || !errors.Is(err, ErrPrivateAddress) {
		t.Fatalf("loopback: %v", err)
	}
	resp, err := (&Sender{AllowPrivate: true}).client().Post(srv.URL, "application/json", nil)
	if err != nil {
		t.Fatalf("allowed: %v", err)
	}
	resp.Body.Close()
}

func TestSign(t *testing.T) {
	at := time.Unix(1700000000, 0)
	m := hmac.New(sha256.New, []byte("s3cret"))
	m.Write([]byte("1700000000.{}"))
	if got, want := Sign("s3cret", at, []byte("{}")), "t=1700000000,v1="+hex.EncodeToString(m.Sum(nil)); got != want {
		t.Fatalf("Sign = %s, want %s", got, want)
	}
}
