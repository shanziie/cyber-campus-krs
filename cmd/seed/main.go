package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shanziie/cyber-campus-krs/internal/config"
	"github.com/shanziie/cyber-campus-krs/internal/db"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	ctx := context.Background()
	pool, err := db.NewPool(ctx, cfg.DatabaseURL, 4)
	if err != nil {
		log.Fatalf("db error: %v", err)
	}
	defer pool.Close()

	hash, err := bcrypt.GenerateFromPassword([]byte(cfg.DemoPassword), bcrypt.DefaultCost)
	if err != nil {
		log.Fatalf("bcrypt error: %v", err)
	}

	faculties := []struct {
		id         string
		name       string
		maxCredits int
	}{
		{"A", "Fakultas A (Sintetis)", 24},
		{"B", "Fakultas B (Sintetis)", 21},
		{"C", "Fakultas C (Sintetis)", 18},
		{"D", "Fakultas D (Sintetis)", 24},
	}

	periodID := "2026-ganjil-demo"
	opensAt := time.Now().UTC().Add(-1 * time.Hour)
	closesAt := time.Now().UTC().Add(24 * time.Hour)

	if _, err := pool.Exec(ctx,
		`INSERT INTO periods (id, opens_at, closes_at) VALUES ($1, $2, $3) ON CONFLICT (id) DO NOTHING`,
		periodID, opensAt, closesAt,
	); err != nil {
		log.Fatalf("seed period: %v", err)
	}

	for _, f := range faculties {
		if _, err := pool.Exec(ctx,
			`INSERT INTO faculties (id, name) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING`,
			f.id, f.name,
		); err != nil {
			log.Fatalf("seed faculty %s: %v", f.id, err)
		}

		if _, err := pool.Exec(ctx,
			`INSERT INTO faculty_rules (faculty_id, period_id, max_credits, version)
			 VALUES ($1, $2, $3, 1) ON CONFLICT (faculty_id, period_id) DO NOTHING`,
			f.id, periodID, f.maxCredits,
		); err != nil {
			log.Fatalf("seed rule %s: %v", f.id, err)
		}

		for i := 1; i <= 10; i++ {
			classID := fmt.Sprintf("%s-%03d", f.id, i)
			courseCode := fmt.Sprintf("MK-%s-%02d", f.id, i)
			if _, err := pool.Exec(ctx,
				`INSERT INTO classes (id, period_id, faculty_id, course_code, credits, slot, quota, enrolled_count)
				 VALUES ($1, $2, $3, $4, 3, $5, 30, 0) ON CONFLICT (id) DO NOTHING`,
				classID, periodID, f.id, courseCode, i,
			); err != nil {
				log.Fatalf("seed class %s: %v", classID, err)
			}
		}
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM students`).Scan(&count); err != nil {
		log.Fatalf("count students: %v", err)
	}

	if count == 0 {
		rows := make([][]any, 0, 7000)
		idx := 1
		for _, f := range faculties {
			for i := 0; i < 1750; i++ {
				rows = append(rows, []any{fmt.Sprintf("demo%04d", idx), f.id, string(hash)})
				idx++
			}
		}
		_, err = pool.CopyFrom(
			ctx,
			pgx.Identifier{"students"},
			[]string{"id", "faculty_id", "password_hash"},
			pgx.CopyFromRows(rows),
		)
		if err != nil {
			log.Fatalf("copy students: %v", err)
		}
		log.Printf("Berhasil seed %d akun sintetis", len(rows))
	} else {
		log.Printf("Students sudah ada (%d baris), lewati seed", count)
	}
}