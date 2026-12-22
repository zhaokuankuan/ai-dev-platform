package secretbox

import "testing"

func TestEncryptDecryptAESGCM(t *testing.T) {
	secret := "test-jwt-master-secret"
	plain := "ghp_1234567890abcdefABCDEF_private_pat"
	enc, err := EncryptAESGCM(secret, plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if enc == plain || len(enc) < 20 {
		t.Fatalf("unexpected ciphertext: %q", enc)
	}
	dec, err := DecryptAESGCM(secret, enc)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if dec != plain {
		t.Fatalf("mismatch: got %q want %q", dec, plain)
	}
	if _, err := DecryptAESGCM("wrong-key", enc); err == nil {
		t.Fatalf("expected error when decrypting with wrong key")
	}
}
