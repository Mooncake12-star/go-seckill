// Command benchinit creates benchmark users and a matching JWT file for wrk.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/auth"
	"github.com/Mooncake12-star/go-seckill/internal/conf"
	"github.com/Mooncake12-star/go-seckill/internal/model"
	"github.com/Mooncake12-star/go-seckill/internal/repository"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm/clause"
)

func main() {
	users := flag.Int("users", 2000, "number of benchmark users to create")
	out := flag.String("out", "scripts/wrk/tokens.txt", "output file for JWTs (one per line)")
	flag.Parse()
	if err := run(*users, *out); err != nil {
		log.Fatalf("benchinit: %v", err)
	}
}

func run(n int, out string) error {
	if n <= 0 {
		return fmt.Errorf("users must be positive, got %d", n)
	}
	cfg, err := conf.Load(os.Getenv("SECKILL_CONFIG"))
	if err != nil {
		return err
	}
	store, err := repository.NewMySQLStore(cfg.MySQL)
	if err != nil {
		return err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte("bench123456"), bcrypt.MinCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	var maxID int64
	if err := store.DB().Model(&model.User{}).Select("COALESCE(MAX(id), 0)").Scan(&maxID).Error; err != nil {
		return fmt.Errorf("query max user id: %w", err)
	}

	batch := make([]model.User, 0, n)
	for i := 1; i <= n; i++ {
		id := maxID + int64(i)
		batch = append(batch, model.User{
			ID:       id,
			Username: fmt.Sprintf("bench%d", id),
			Password: string(hash),
		})
	}
	if err := store.DB().Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&batch, 500).Error; err != nil {
		return fmt.Errorf("insert benchmark users: %w", err)
	}

	f, err := os.Create(out)
	if err != nil {
		return fmt.Errorf("create token file: %w", err)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	for _, u := range batch {
		token, err := auth.GenerateToken(cfg.JWT.Secret, u.ID, 24*time.Hour)
		if err != nil {
			return fmt.Errorf("sign token for %d: %w", u.ID, err)
		}
		if _, err := fmt.Fprintln(w, token); err != nil {
			return fmt.Errorf("write token: %w", err)
		}
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("flush token file: %w", err)
	}
	log.Printf("benchinit: created up to %d users, wrote %d tokens to %s", n+int(maxID), n, out)
	return nil
}
