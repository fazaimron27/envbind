package sync

import (
	"strings"
	"testing"
)

func FuzzDecryptPayload(f *testing.F) {
	keys := DeriveKeys("correct horse battery staple", []byte("0123456789abcdef"))
	valid, _ := keys.EncryptPayload(RowAAD("row1", false, 1, "dev"), []byte("payload"))
	f.Add(valid, RowAAD("row1", false, 1, "dev"))
	f.Add("envbind1:AAAA", "aad")
	f.Add("", "")
	f.Add("envbind1:"+strings.Repeat("A", 64), RowAAD("x", true, 0, ""))
	f.Fuzz(func(t *testing.T, envelope, aad string) {
		plain, err := keys.DecryptPayload(aad, envelope)
		if err != nil {
			if plain != nil {
				t.Fatalf("non-nil plaintext on error")
			}
			return
		}
		// A successful open must have been for the seeded valid envelope.
		if aad != RowAAD("row1", false, 1, "dev") || string(plain) != "payload" {
			t.Fatalf("unexpected successful decrypt: %q %q", aad, plain)
		}
	})
}

func FuzzParseKDFParams(f *testing.F) {
	f.Add(DefaultKDFJSON())
	f.Add("")
	f.Add(`{"version":1,"algo":"argon2id","time":3,"memory_kib":65536,"threads":1,"keylen":32}`)
	f.Add(`{"version":1,"algo":"argon2id","time":999,"memory_kib":999999999,"threads":1,"keylen":32}`)
	f.Add(`{"version":1,"algo":"argon2id","unknown":true}`)
	f.Fuzz(func(t *testing.T, raw string) {
		p, err := ParseKDFParams(raw)
		if err == nil {
			if err := p.Validate(); err != nil {
				t.Fatalf("ParseKDFParams returned invalid params without error: %+v %v", p, err)
			}
		}
	})
}

func FuzzRowAADAndRecord(f *testing.F) {
	f.Add("dev", "KEY", "value", "dev1")
	f.Add("a", "b", "line1\nline2", "host")
	f.Fuzz(func(t *testing.T, bindingName, key, value, device string) {
		// AAD construction must be deterministic and never panic.
		a := RowAAD(key, false, 1, device)
		if a != RowAAD(key, false, 1, device) {
			t.Fatal("nondeterministic AAD")
		}
		keys := DeriveKeys("correct horse battery staple", []byte("0123456789abcdef"))
		_ = keys.RowID(bindingName, key)
		_ = keys.ValueHash(value)
	})
}
