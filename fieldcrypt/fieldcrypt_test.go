package fieldcrypt_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/openmindednewby/go-kit/fieldcrypt"
)

func key(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }

func ring(t *testing.T, spec, current string) *fieldcrypt.Keyring {
	t.Helper()
	k, err := fieldcrypt.Parse(spec, current)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return k
}

func TestSeal_WithCurrentKey_HidesThePlaintextAndOpensBack(t *testing.T) {
	keys := ring(t, "k1:"+key(1), "k1")

	sealed, err := keys.Seal("Ann Example", "people.name|t1|u1")

	opened, openErr := keys.Open(sealed, "people.name|t1|u1")
	if err != nil || openErr != nil || strings.Contains(sealed, "Ann") || opened != "Ann Example" {
		t.Fatalf("sealed %q err %v, opened %q err %v; want ciphertext without the name that opens to it", sealed, err, opened, openErr)
	}
}

func TestOpen_WithValueSealedUnderRetiredKey_ReturnsThePlaintext(t *testing.T) {
	old := ring(t, "k1:"+key(1), "k1")
	sealed, _ := old.Seal("sample-value", "people.secret|t1|u1")
	rotated := ring(t, "k1:"+key(1)+",k2:"+key(2), "k2")

	opened, err := rotated.Open(sealed, "people.secret|t1|u1")

	if err != nil || opened != "sample-value" || !rotated.NeedsRotation(sealed) {
		t.Fatalf("opened %q err %v needs rotation %v; want the secret, nil, true", opened, err, rotated.NeedsRotation(sealed))
	}
}

func TestOpen_WithAnotherRowsContext_Fails(t *testing.T) {
	keys := ring(t, "k1:"+key(1), "k1")
	sealed, _ := keys.Seal("Ann Example", "people.name|t1|u1")

	_, err := keys.Open(sealed, "people.name|t1|u2")

	if err == nil {
		t.Fatal("open under another user's context succeeded; want an error")
	}
}

func TestOpen_WithKeyNotInTheRing_FailsWithUnknownKey(t *testing.T) {
	sealed, _ := ring(t, "k9:"+key(9), "k9").Seal("x", "c")

	_, err := ring(t, "k1:"+key(1), "k1").Open(sealed, "c")

	if err == nil || !strings.Contains(err.Error(), "k9") {
		t.Fatalf("err %v; want an unknown key error naming k9", err)
	}
}

func TestOpen_WithLegacyPlaintext_ReturnsItUnchanged(t *testing.T) {
	keys := ring(t, "k1:"+key(1), "k1")

	opened, err := keys.Open("Ann Example", "c")

	if err != nil || opened != "Ann Example" || !keys.NeedsRotation("Ann Example") {
		t.Fatalf("opened %q err %v; want the legacy value back, marked for re-sealing", opened, err)
	}
}

func TestParse_WithShortKey_Fails(t *testing.T) {
	for _, size := range []int{5, 16, 24} {
		_, err := fieldcrypt.Parse("k1:"+base64.StdEncoding.EncodeToString(make([]byte, size)), "k1")

		if err == nil {
			t.Errorf("parse accepted a %d-byte key; want an error", size)
		}
	}
}

func TestParse_WithCurrentIDMissingFromSpec_Fails(t *testing.T) {
	_, err := fieldcrypt.Parse("k1:"+key(1), "k2")

	if err == nil {
		t.Fatal("parse accepted a current key id the ring does not hold; want an error")
	}
}

func TestParse_WithAKeyInTheWrongPlace_FailsWithoutShowingIt(t *testing.T) {
	secret := key(7)

	for name, in := range map[string]struct{ spec, current string }{
		"key without an id":    {"k1:" + key(1) + "," + secret, "k1"},
		"id and key swapped":   {"k1:" + key(1) + "," + secret + ":k2", "k1"},
		"key as current id":    {"k1:" + key(1), secret},
		"key used as its id":   {secret + ":" + secret + "," + secret + ":" + secret, "k1"},
		"key as id, short key": {secret + ":c2hvcnQ=", "k1"},
	} {
		_, err := fieldcrypt.Parse(in.spec, in.current)

		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: err %v; want an error that does not contain the key", name, err)
		}
	}
}

func TestParse_WithARepeatedID_Fails(t *testing.T) {
	_, err := fieldcrypt.Parse("k1:"+key(1)+",k2:"+key(2)+",k1:"+key(3), "k2")

	if err == nil || !strings.Contains(err.Error(), "entry 3") {
		t.Fatalf("err %v; want an error naming entry 3", err)
	}
}

func TestDev_WhenBuiltTwice_OpensItsOwnValuesButNoOtherRingDoes(t *testing.T) {
	sealed, err := fieldcrypt.Dev().Seal("sample-value", "c")

	opened, openErr := fieldcrypt.Dev().OpenSealed(sealed, "c")

	_, otherErr := ring(t, "dev:"+key(1), "dev").OpenSealed(sealed, "c")
	if err != nil || openErr != nil || opened != "sample-value" || otherErr == nil {
		t.Fatalf("seal %v, opened %q err %v, other ring err %v; want sample-value and an error from the other ring", err, opened, openErr, otherErr)
	}
}

func TestNeedsRotation_WithValueUnderTheCurrentKey_ReturnsFalse(t *testing.T) {
	keys := ring(t, "k1:"+key(1)+",k2:"+key(2), "k2")
	sealed, err := keys.Seal("sample-value", "c")

	needed := keys.NeedsRotation(sealed)

	if err != nil || needed {
		t.Fatalf("seal err %v, needs rotation %v; want nil and false", err, needed)
	}
}

func TestMAC_WithSameValue_DependsOnContextAndKey(t *testing.T) {
	first, second := ring(t, "k1:"+key(1), "k1"), ring(t, "k2:"+key(2), "k2")

	same, again := first.MAC("123456", "code|u1"), first.MAC("123456", "code|u1")

	if same != again || same == first.MAC("123456", "code|u2") || same == second.MAC("123456", "code|u1") {
		t.Fatalf("mac %q again %q; want a stable value that changes with the context and with the key", same, again)
	}
}

func TestOpenSealed_WithSealedValue_ReturnsThePlaintext(t *testing.T) {
	keys := ring(t, "k1:"+key(1), "k1")
	sealed, _ := keys.Seal("sample-value", "links.key|t1|c1")

	opened, err := keys.OpenSealed(sealed, "links.key|t1|c1")

	if err != nil || opened != "sample-value" {
		t.Fatalf("opened %q err %v; want sample-value", opened, err)
	}
}

func TestOpenSealed_WithUnsealedValue_FailsWithErrNotSealed(t *testing.T) {
	keys := ring(t, "k1:"+key(1), "k1")

	for _, stored := range []string{"sample-value", "", "ENC1:k1:AAAA"} {
		opened, err := keys.OpenSealed(stored, "links.key|t1|c1")

		if !errors.Is(err, fieldcrypt.ErrNotSealed) || opened != "" || (stored != "" && strings.Contains(err.Error(), stored)) {
			t.Errorf("stored %q: opened %q err %v; want ErrNotSealed, no value and no value in the message", stored, opened, err)
		}
	}
}

func TestOpenSealed_WithAnotherContext_Fails(t *testing.T) {
	keys := ring(t, "k1:"+key(1), "k1")
	sealed, _ := keys.Seal("sample-value", "links.key|t1|c1")

	for _, other := range []string{"links.key|t2|c1", "links.key|t1|c2"} {
		opened, err := keys.OpenSealed(sealed, other)

		if err == nil || opened != "" {
			t.Errorf("context %q: opened %q err %v; want an error and no value", other, opened, err)
		}
	}
}
