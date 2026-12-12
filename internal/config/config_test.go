package config

import "testing"

func TestLoadValidation(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DB_HOST", "")
	t.Setenv("JWT_SECRET", "short")
	if _, err := Load(); err == nil {
		t.Fatal("seharusnya gagal jika DB_HOST kosong")
	}

	t.Setenv("DB_HOST", "127.0.0.1")
	t.Setenv("DB_USER", "krs")
	t.Setenv("DB_PASSWORD", "krs_dev_password")
	t.Setenv("DB_NAME", "krs_demo")
	t.Setenv("JWT_SECRET", "kurang_dari_32_karakter")
	if _, err := Load(); err == nil {
		t.Fatal("seharusnya gagal jika JWT_SECRET < 32 karakter")
	}

	t.Setenv("JWT_SECRET", "ini_secret_lokal_yang_panjangnya_lebih_dari_32_karakter")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DBMaxConns != 12 {
		t.Fatalf("expected DBMaxConns=12, got %d", cfg.DBMaxConns)
	}
	if cfg.JWTIssuer != "cyber-campus-krs" {
		t.Fatalf("expected JWTIssuer=cyber-campus-krs, got %s", cfg.JWTIssuer)
	}
}