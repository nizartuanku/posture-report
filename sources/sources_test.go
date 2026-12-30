package sources

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

// makeDB writes a minimal Sentinel-schema database with the given rows.
func makeDB(t *testing.T, name string, rows [][2]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE findings(
		id TEXT PRIMARY KEY, fingerprint TEXT, module TEXT, target TEXT, check_id TEXT,
		title TEXT, severity TEXT, status TEXT, remediation TEXT, evidence TEXT,
		group_id TEXT, first_seen TIMESTAMP, last_seen TIMESTAMP, resolved_at TIMESTAMP, absent_streak INT)`); err != nil {
		t.Fatal(err)
	}
	for i, r := range rows {
		module, status := r[0], r[1]
		_, err := db.Exec(`INSERT INTO findings(id,fingerprint,module,target,check_id,title,severity,status,remediation,first_seen,last_seen)
			VALUES(?,?,?,?,?,?,?,?,?,datetime('now'),datetime('now'))`,
			name+string(rune('a'+i)), "fp", module, "t", "chk", "a problem", "high", status, "fix it")
		if err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestReadReturnsOnlyOpenGroupedByModule(t *testing.T) {
	path := makeDB(t, "certwatch.db", [][2]string{
		{"certwatch", "open"},
		{"certwatch", "open"},
		{"certwatch", "resolved"}, // must be excluded
	})
	items, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("want 1 module group, got %d", len(items))
	}
	if items[0].Module != "certwatch" || items[0].Product != "CertLight" {
		t.Errorf("module/product wrong: %+v", items[0])
	}
	if len(items[0].Findings) != 2 {
		t.Errorf("want 2 open findings (resolved excluded), got %d", len(items[0].Findings))
	}
}

// A tool that found nothing, or has not scanned yet, is still a connected tool.
func TestReadReturnsToolsWithoutOpenFindings(t *testing.T) {
	items, err := Read(makeDB(t, "certlight.db", [][2]string{{"certwatch", "resolved"}}))
	if err != nil || len(items) != 1 || !items[0].Assessed || items[0].ScanState || len(items[0].Findings) != 0 {
		t.Fatalf("a tool with only resolved findings: %+v, %v", items, err)
	}
	items, err = Read(makeDB(t, "patchlight.db", nil))
	if err != nil || len(items) != 1 || items[0].Product != "Patchlight" || items[0].Assessed {
		t.Fatalf("a tool that never scanned: %+v, %v", items, err)
	}
}

func TestReadScanStatus(t *testing.T) {
	path := makeDB(t, "certlight.db", nil)
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE targets(module TEXT, raw TEXT, canonical TEXT)`,
		`INSERT INTO targets VALUES('certwatch','a','a:443'),('certwatch','b','b:443'),('certwatch','c','c:443')`,
		`CREATE TABLE scan_status(module TEXT, target TEXT, last_attempt TIMESTAMP, last_success TIMESTAMP, last_error TEXT, failures INT, next_try TIMESTAMP)`,
		`INSERT INTO scan_status VALUES('certwatch','a:443',datetime('now'),datetime('now'),'',0,NULL),('certwatch','b:443',datetime('now'),NULL,'connection refused',2,NULL)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	items, err := Read(path)
	if err != nil || len(items) != 1 {
		t.Fatalf("%+v, %v", items, err)
	}
	it := items[0]
	if !it.Assessed || !it.ScanState || it.Targets != 3 || len(it.Unscanned) != 2 {
		t.Fatalf("scope = %+v", it)
	}
	if it.Unscanned[0].Reason != "connection refused" || it.Unscanned[1].Target != "c:443" {
		t.Fatalf("unscanned = %+v", it.Unscanned)
	}
}

func TestReadNonSentinelDBErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.db")
	db, _ := sql.Open("sqlite3", path)
	db.Exec(`CREATE TABLE other(x INT)`)
	db.Close()
	if _, err := Read(path); err == nil {
		t.Fatal("a database without a findings table should error, not silently return nothing")
	}
}

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.db"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.sqlite"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	found, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 2 {
		t.Errorf("want 2 db files discovered, got %d: %v", len(found), found)
	}
}
