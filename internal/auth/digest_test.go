package auth

import (
	"strings"
	"testing"

	"github.com/apix/apix/internal/model"
)

func TestDigestAuthorizationRFC7616Vectors(t *testing.T) {
	challenge := DigestChallenge{
		Realm: "testrealm@host.com", Nonce: "dcd98b7102dd2f0e8b11d0f600bfb0c093", Qop: "auth", Algorithm: "MD5",
	}
	value, err := DigestAuthorization(model.Auth{Username: "Mufasa", Password: "Circle Of Life"}, challenge, "GET", "/dir/index.html", "0a4f113b", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(value, `response="6629fae49393a05397450978507c4ef1"`) || !strings.Contains(value, "qop=auth") || !strings.Contains(value, "nc=00000001") || !strings.Contains(value, `uri="/dir/index.html"`) {
		t.Fatalf("RFC 2617 MD5 vector mismatch: %s", value)
	}
	challenge = DigestChallenge{
		Realm: "http-auth@example.org", Nonce: "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", Qop: "auth", Algorithm: "SHA-256",
	}
	value, err = DigestAuthorization(model.Auth{Username: "Mufasa", Password: "Circle of Life"}, challenge, "GET", "/dir/index.html", "f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(value, `response="753927fa0e85d155564e2e272a28d1802ca10daf4496794697cf8db5856cb6c1"`) {
		t.Fatalf("RFC 7616 SHA-256 vector mismatch: %s", value)
	}
}

func TestParseDigestChallengeFindsSchemeAmongOthers(t *testing.T) {
	header := `Basic realm="basic", Digest realm="a, b", nonce="n-1", qop="auth,auth-int", opaque="o\"1", algorithm="MD5-sess", stale=TRUE`
	ch, ok := ParseDigestChallenge(header)
	if !ok {
		t.Fatal("challenge not found")
	}
	want := DigestChallenge{Realm: "a, b", Nonce: "n-1", Opaque: `o"1`, Algorithm: "MD5-sess", Qop: "auth,auth-int", Stale: true}
	if ch != want {
		t.Fatalf("challenge = %#v, want %#v", ch, want)
	}
	for _, header := range []string{"", "Basic realm=\"x\"", "Digest realm=\"x\"", "Digested nonce=\"n\""} {
		if _, ok := ParseDigestChallenge(header); ok {
			t.Errorf("%q parsed as digest", header)
		}
	}
}

func TestDigestAuthorizationSupportsSessionAndLegacyQop(t *testing.T) {
	for _, algorithm := range []string{"MD5-sess", "SHA-256-sess", "SHA-512-256", "SHA-512-256-sess"} {
		value, err := DigestAuthorization(model.Auth{Username: "u", Password: "p"}, DigestChallenge{Realm: "r", Nonce: "n", Algorithm: algorithm}, "POST", "/x?y=1", "cnonce", 1)
		if err != nil || !strings.Contains(value, "algorithm="+algorithm) {
			t.Errorf("%s: %v %s", algorithm, err, value)
		}
	}
	value, err := DigestAuthorization(model.Auth{Username: "u", Password: "p"}, DigestChallenge{Realm: "r", Nonce: "n"}, "GET", "/", "cnonce", 1)
	if err != nil || strings.Contains(value, "qop=") || strings.Contains(value, "nc=") || strings.Contains(value, "cnonce=") {
		t.Fatalf("legacy qop omitted: %v %s", err, value)
	}
	if _, err := DigestAuthorization(model.Auth{Username: "u"}, DigestChallenge{Realm: "r", Nonce: "n", Qop: "auth-int"}, "GET", "/", "c", 1); err == nil {
		t.Fatal("qop=auth-int accepted")
	}
	if _, err := DigestAuthorization(model.Auth{}, DigestChallenge{Realm: "r", Nonce: "n"}, "GET", "/", "c", 1); err == nil {
		t.Fatal("empty username accepted")
	}
	if _, err := DigestAuthorization(model.Auth{Username: "u"}, DigestChallenge{Realm: "r", Nonce: "n", Algorithm: "SHA-1"}, "GET", "/", "c", 1); err == nil {
		t.Fatal("unknown algorithm accepted")
	}
}
