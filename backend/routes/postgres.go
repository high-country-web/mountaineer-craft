package routes

import (
	"backend/utils"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

var websiteDB *sql.DB

func ConnectWebsiteDB() error {
	db, err := sql.Open("postgres", os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(4)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err = migrateWebsite(ctx, db); err != nil {
		db.Close()
		return fmt.Errorf("website database setup: %w", err)
	}
	websiteDB = db
	return nil
}

func migrateWebsite(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(48372191);
CREATE TABLE IF NOT EXISTS website_migrations(version integer PRIMARY KEY, applied_at timestamptz DEFAULT now())`)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, styleSchema); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO website_migrations(version) VALUES(1) ON CONFLICT DO NOTHING")
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return tx.Commit()
	}
	_, err = tx.ExecContext(ctx, `
CREATE TABLE website_users(
 id text PRIMARY KEY, username text NOT NULL DEFAULT '', avatar text NOT NULL DEFAULT '',
 first_login timestamptz,last_login timestamptz,login_count bigint NOT NULL DEFAULT 0,
 minecraft_uuid text NOT NULL DEFAULT '',link_checked_at timestamptz);
CREATE INDEX website_logins ON website_users(last_login DESC,id DESC) WHERE first_login IS NOT NULL;
CREATE TABLE billing_records(record_key text PRIMARY KEY, value text NOT NULL);
CREATE TABLE download_grants(account_key text NOT NULL,session_id text NOT NULL,paid boolean NOT NULL,
 PRIMARY KEY(account_key,session_id))`)
	if err != nil {
		return err
	}
	// SCAN can return duplicates. Redis stays read-only during the import.
	for _, pattern := range []string{websiteUserPrefix + "*", "billing:v1:test:*", "billing:v1:live:*"} {
		it := utils.Rdb.Scan(ctx, 0, pattern, 500).Iterator()
		for it.Next(ctx) {
			key := it.Val()
			if key == websiteUserPrefix+"index" {
				continue
			}
			suffix := strings.TrimSuffix(pattern, "*")
			id := strings.TrimPrefix(key, suffix)
			switch {
			case suffix == websiteUserPrefix:
				row, e := utils.Rdb.HGetAll(ctx, key).Result()
				if e != nil {
					return e
				}
				_, err = tx.ExecContext(ctx, `INSERT INTO website_users(id,username,avatar,first_login,last_login,login_count,minecraft_uuid,link_checked_at)
VALUES($1,$2,$3,NULLIF($4,'')::timestamptz,NULLIF($5,'')::timestamptz,COALESCE(NULLIF($6,'')::bigint,0),$7,NULLIF($8,'')::timestamptz) ON CONFLICT DO NOTHING`, id, row["username"], row["avatar"], row["first_login"], row["last_login"], row["login_count"], row["minecraft_uuid"], row["link_checked_at"])
			case strings.HasPrefix(id, "checkout-limit:"):
				continue
			case strings.HasPrefix(id, "downloads:"):
				states, e := utils.Rdb.HGetAll(ctx, key).Result()
				if e != nil {
					return e
				}
				for session, state := range states {
					if state != "paid" && state != "revoked" {
						return errors.New("unexpected download grant state")
					}
					if _, e = tx.ExecContext(ctx, `INSERT INTO download_grants VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, key, session, state == "paid"); e != nil {
						return e
					}
				}
			default:
				v, e := utils.Rdb.Get(ctx, key).Result()
				if e != nil {
					return e
				}
				_, err = tx.ExecContext(ctx, "INSERT INTO billing_records VALUES($1,$2) ON CONFLICT DO NOTHING", key, v)
			}
			if err != nil {
				return err
			}
		}
		if err = it.Err(); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	log.Print("Website PostgreSQL migration v1 committed")
	return nil
}

type postgresBillingStore struct{ db *sql.DB }

func (s postgresBillingStore) get(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM billing_records WHERE record_key=$1", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s postgresBillingStore) put(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO billing_records VALUES($1,$2) ON CONFLICT(record_key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s postgresBillingStore) once(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	if ttl > 0 {
		return utils.Rdb.SetNX(ctx, key, value, ttl).Result()
	}
	r, err := s.db.ExecContext(ctx, "INSERT INTO billing_records VALUES($1,$2) ON CONFLICT DO NOTHING", key, value)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}

func (s postgresBillingStore) unlocked(ctx context.Context, key string) (bool, error) {
	var paid bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM download_grants WHERE account_key=$1 AND paid)", key).Scan(&paid)
	return paid, err
}

func (s postgresBillingStore) grant(ctx context.Context, key, session string, paid bool) error {
	// Revocations win even when a successful payment webhook arrives late.
	_, err := s.db.ExecContext(ctx, `INSERT INTO download_grants VALUES($1,$2,$3)
ON CONFLICT(account_key,session_id) DO UPDATE SET paid=false WHERE NOT excluded.paid`, key, session, paid)
	return err
}
