package infractions

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

type InfractionType string

const (
	InfractionBan   InfractionType = "ban"
	InfractionMute  InfractionType = "mute"
	InfractionWarn  InfractionType = "warn"
	InfractionUnban InfractionType = "unban"
)

type Infraction struct {
	UserID      string         `json:"user_id"`
	GuildID     string         `json:"guild_id"`
	ModeratorID string         `json:"moderator_id"`
	Type        InfractionType `json:"type"`
	Reason      string         `json:"reason"`
	Timestamp   time.Time      `json:"timestamp"`
}

type Mute struct {
	UserID    string    `json:"user_id"`
	ServerIDs []string  `json:"server_ids"`
	ExpiresAt time.Time `json:"expires_at"`
}

var db *sql.DB

// BuildMySQLDSN builds a DSN like:
func BuildMySQLDSN(user, pass, host, port, dbname string) string {
	if port == "" {
		port = "3306"
	}
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true&loc=UTC&charset=utf8mb4&multiStatements=true",
		user, pass, host, port, dbname)
}

// InitDB opens a MySQL connection and ensures schema exists.
func InitDB(dsn string) error {
	var err error
	db, err = sql.Open("mysql", dsn)
	if err != nil {
		return err
	}

	// Basic pool tuning
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	// Verify the connection
	if err := db.Ping(); err != nil {
		return err
	}

	// Create tables / indexes if missing
	schema := `
CREATE TABLE IF NOT EXISTS infractions (
	id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
	user_id VARCHAR(64) NOT NULL,
	guild_id VARCHAR(64) NOT NULL,
	moderator_id VARCHAR(64) NOT NULL,
	type VARCHAR(16) NOT NULL,
	reason TEXT,
	timestamp DATETIME NOT NULL,
	PRIMARY KEY (id),
	INDEX idx_infractions_user_id (user_id),
	INDEX idx_infractions_guild_id (guild_id),
	INDEX idx_infractions_type_ts (type, timestamp)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS mutes (
	user_id VARCHAR(64) NOT NULL,
	server_ids TEXT NOT NULL,  
	expires_at DATETIME NOT NULL,
	PRIMARY KEY (user_id),
	INDEX idx_mutes_expires_at (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
`
	// muysql driver supports multiple statements by default if they are separated by semicolons.
	// If your DSN disables multiStatements, split and exec individually.
	_, err = db.Exec(schema)
	return err
}

// CloseDB closes the database connection
func CloseDB() error {
	if db != nil {
		return db.Close()
	}
	return nil
}

func RecordInfraction(infraction Infraction) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stmt, err := db.PrepareContext(ctx, `
		INSERT INTO infractions (user_id, guild_id, moderator_id, type, reason, timestamp)
		VALUES (?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	_, err = stmt.ExecContext(
		ctx,
		infraction.UserID,
		infraction.GuildID,
		infraction.ModeratorID,
		string(infraction.Type),
		infraction.Reason,
		infraction.Timestamp.UTC(),
	)
	return err
}

func GetUserInfractions(userID string) ([]Infraction, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rows, err := db.QueryContext(ctx, `
		SELECT user_id, guild_id, moderator_id, type, reason, timestamp
		FROM infractions
		WHERE user_id = ?
		ORDER BY timestamp DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var infractions []Infraction
	for rows.Next() {
		var inf Infraction
		var typeStr string
		if err := rows.Scan(
			&inf.UserID,
			&inf.GuildID,
			&inf.ModeratorID,
			&typeStr,
			&inf.Reason,
			&inf.Timestamp,
		); err != nil {
			return nil, err
		}
		inf.Type = InfractionType(typeStr)
		infractions = append(infractions, inf)
	}
	return infractions, rows.Err()
}

func StoreMute(userID string, serverIDs []string, expiresAt time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	serverIDsJSON, err := json.Marshal(serverIDs)
	if err != nil {
		return err
	}

	stmt, err := db.PrepareContext(ctx, `
		INSERT INTO mutes (user_id, server_ids, expires_at)
		VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE
			server_ids = VALUES(server_ids),
			expires_at = VALUES(expires_at)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	_, err = stmt.ExecContext(ctx, userID, string(serverIDsJSON), expiresAt.UTC())
	return err
}

func GetExpiredMutes() ([]Mute, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rows, err := db.QueryContext(ctx, `
		SELECT user_id, server_ids, expires_at
		FROM mutes
		WHERE expires_at <= ?
	`, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var mutes []Mute
	for rows.Next() {
		var mute Mute
		var serverIDsJSON string
		if err := rows.Scan(&mute.UserID, &serverIDsJSON, &mute.ExpiresAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(serverIDsJSON), &mute.ServerIDs)
		mutes = append(mutes, mute)
	}
	return mutes, rows.Err()
}

func RemoveMute(userID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stmt, err := db.PrepareContext(ctx, `DELETE FROM mutes WHERE user_id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	_, err = stmt.ExecContext(ctx, userID)
	return err
}

func ExtendMute(userID string, newExpiresAt time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stmt, err := db.PrepareContext(ctx, `
	  UPDATE mutes
	  SET expires_at = ?
	  WHERE user_id = ?
	 `)
	if err != nil {
		return err
	}
	defer stmt.Close()

	result, err := stmt.ExecContext(ctx, newExpiresAt.UTC(), userID)
	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if rowsAffected == 0 {
		return fmt.Errorf("no active mute found for user")
	}

	return nil
}

func GetActiveMute(userID string) (*Mute, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var mute Mute
	var serverIDsJSON string

	err := db.QueryRowContext(ctx, `
		SELECT user_id, server_ids, expires_at
		FROM mutes
		WHERE user_id = ? AND expires_at > ?
	`, userID, time.Now().UTC()).Scan(&mute.UserID, &serverIDsJSON, &mute.ExpiresAt)

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil // No active mute
		}
		return nil, err
	}

	_ = json.Unmarshal([]byte(serverIDsJSON), &mute.ServerIDs)
	return &mute, nil
}
