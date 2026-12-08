package main

// Database backup (plan §4.2). --backup-now writes a consistent
// snapshot of the store (SQLite VACUUM INTO, safe under WAL),
// gzips it into WEEB_BACKUP_DIR (default ./backups), and prunes
// to the newest 30 snapshots. A scheduler (Railway cron, systemd
// timer, or plain cron) runs it daily; see docs/OPERATIONS.md.
//
// Object storage: when WEEB_BACKUP_UPLOAD_CMD is set, it is run
// through sh with the snapshot path appended, e.g.
//   WEEB_BACKUP_UPLOAD_CMD='rclone copyto - remote:weebclone-backups'
// (the path is appended as a separate argv by the shell line:
// "<cmd> <path>"). If the upload fails the local snapshot is kept
// and the command exits non-zero.

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const backupKeep = 30

func backupDir() string {
	if d := os.Getenv("WEEB_BACKUP_DIR"); d != "" {
		return d
	}
	return "./backups"
}

func runBackup(st *Store) (string, error) {
	dir := backupDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	stamp := time.Now().UTC().Format("2006-01-02-150405")
	raw := filepath.Join(dir, "weeb-"+stamp+".db")
	gz := raw + ".gz"
	if err := st.BackupTo(raw); err != nil {
		return "", fmt.Errorf("snapshot: %w", err)
	}
	if err := gzipFile(raw, gz); err != nil {
		os.Remove(raw)
		return "", err
	}
	os.Remove(raw)
	if err := pruneBackups(dir); err != nil {
		return gz, fmt.Errorf("prune: %w", err)
	}
	if cmd := os.Getenv("WEEB_BACKUP_UPLOAD_CMD"); cmd != "" {
		out, err := exec.Command("sh", "-c", cmd+" "+shellQuote(gz)).CombinedOutput()
		if err != nil {
			return gz, fmt.Errorf("backup upload failed: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}
	return gz, nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func gzipFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	gw := gzip.NewWriter(out)
	if _, err := io.Copy(gw, in); err != nil {
		out.Close()
		return err
	}
	if err := gw.Close(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func pruneBackups(dir string) error {
	entries, err := filepath.Glob(filepath.Join(dir, "weeb-*.db.gz"))
	if err != nil {
		return err
	}
	sort.Strings(entries) // timestamped names sort chronologically
	for len(entries) > backupKeep {
		if err := os.Remove(entries[0]); err != nil {
			return err
		}
		entries = entries[1:]
	}
	return nil
}
