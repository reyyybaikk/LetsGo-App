package utils

import "testing"

func TestJWTIncludesAdditionalRolesAndGlobalWarehouseAccess(t *testing.T) {
	const secret = "test-secret"
	token, err := GenerateJWT(
		"user-id",
		"norman",
		"pic_gudang",
		[]string{"pic_gudang", "pemeriksa"},
		1,
		nil,
		"Norman",
		secret,
		false,
		true,
		false,
	)
	if err != nil {
		t.Fatalf("GenerateJWT() error = %v", err)
	}

	claims, err := ValidateJWT(token, secret)
	if err != nil {
		t.Fatalf("ValidateJWT() error = %v", err)
	}
	if !claims.HasRole("PEMERIKSA") || !claims.HasRole("pic_gudang") {
		t.Fatalf("roles = %#v; ingin pic_gudang dan pemeriksa", claims.Roles)
	}
	if !claims.GlobalWarehouseAccess {
		t.Fatal("GlobalWarehouseAccess = false; ingin true")
	}
}

func TestCheckPasswordHashRejectsPlaintextEvenWhenLegacyFlagIsSet(t *testing.T) {
	t.Setenv("ALLOW_LEGACY_PLAINTEXT_PASSWORDS", "true")
	if CheckPasswordHash("legacy-password", "legacy-password") {
		t.Fatal("plaintext password must not be accepted as an active credential")
	}
}

func TestCheckPasswordHashStillAcceptsBcrypt(t *testing.T) {
	password := "hashed-password"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if !CheckPasswordHash(password, hash) {
		t.Fatal("CheckPasswordHash() rejected valid bcrypt password")
	}
}
