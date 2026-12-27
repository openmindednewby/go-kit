// Package frozen keeps stored rows as they were written: a trigger refuses every change, and a seal finds damaged content.
package frozen

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"io/fs"
)

// ErrDamaged means that content differs from what was sealed.
var ErrDamaged = errors.New("frozen: content differs from its seal")

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Seal is the size and SHA-256 checksum of stored content.
type Seal struct {
	Size   int64
	SHA256 string
}

// Migrations returns the goose SQL migration for platform.freeze(table, deletable), which a later migration of the caller calls for each table.
// It refuses update, delete and truncate; rows whose boolean column named by deletable is true may be deleted. Only a plain table can be frozen.
// The table owner, a superuser and a role that may set session_replication_role get past the trigger, so the app must connect as none of them.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil
	}
	return sub
}

// SealOf measures content before it is stored.
func SealOf(content []byte) Seal {
	sum := sha256.Sum256(content)
	return Seal{Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}
}

// Check returns ErrDamaged unless the content is exactly what was sealed.
func (s Seal) Check(content []byte) error {
	if SealOf(content) != s {
		return ErrDamaged
	}
	return nil
}
