package db

import (
	"database/sql"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// DB holds the database client connection pool wrapper
type DB struct {
	*sql.DB
}

// InitDB initializes a PostgreSQL connection pool using the pgx driver.
func InitDB(dataSourceName string) (*DB, error) {
	// Standard database/sql wrapper using pgx stdlib
	db, err := sql.Open("pgx", dataSourceName)
	if err != nil {
		return nil, err
	}

	// Configure pool parameters.
	// ConnMaxLifetime at 5 min caused all connections to expire in a tight
	// burst around the 5-minute mark, making DB queries fail silently during
	// the recycling window and surfacing as spurious 403s in auth middleware.
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)

	// Verify connection
	if err := db.Ping(); err != nil {
		return nil, err
	}

	return &DB{db}, nil
}
