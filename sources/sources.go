// Package sources reads the open findings out of another Hexward tool's SQLite
// database, read-only. Every tool in the line writes the same findings schema
// (that's the whole point of Hexward Core), so Posture Report can open each
// tool's db beside it, read what it found, and never write a byte. One db file
// may hold more than one module; Read groups by module into posture.Items.
package sources

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nizartuanku/posture-report/core"
	"github.com/nizartuanku/posture-report/posture"
)

// openDB is swappable in tests; production opens the file read-only.
var openDB = func(path string) (*sql.DB, error) {
	return sql.Open("sqlite3", "file:"+path+"?mode=ro&_busy_timeout=2000")
}

// Read returns the OPEN findings in one Hexward database, grouped by module,
// with a word on whether the tool ever scanned anything. A tool without open
// findings is returned too: "nothing found" and "not connected" are different.
// A file that has no findings table (not a Hexward db) is a user-facing error,
// so the caller can warn and skip it rather than failing the whole report.
func Read(path string) ([]posture.Item, error) {
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return readDB(db, path)
}

func readDB(db *sql.DB, path string) ([]posture.Item, error) {
	rows, err := db.Query(`
SELECT fingerprint, module, target, check_id, title, severity, status, remediation, evidence,
       first_seen, last_seen
FROM findings WHERE status = 'open'`)
	if err != nil {
		return nil, fmt.Errorf("%s: not a readable Hexward database (%w)", filepath.Base(path), err)
	}
	defer rows.Close()

	byModule := map[string][]core.Finding{}
	for rows.Next() {
		var (
			f        core.Finding
			sev, st  string
			evidence sql.NullString
			first    time.Time
			last     time.Time
		)
		// fingerprint lets the dashboard ask AI Assist about one exact finding.
		var fp sql.NullString
		if err := rows.Scan(&fp, &f.Module, &f.Target, &f.Check, &f.Title, &sev, &st,
			&f.Remediation, &evidence, &first, &last); err != nil {
			return nil, err
		}
		f.Fingerprint = fp.String
		f.Severity = core.Severity(sev)
		f.Status = core.FindingStatus(st)
		f.FirstSeen, f.LastSeen = first, last
		if evidence.Valid && evidence.String != "" {
			_ = json.Unmarshal([]byte(evidence.String), &f.Evidence)
		}
		byModule[f.Module] = append(byModule[f.Module], f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	info, err := readScope(db, path)
	if err != nil {
		return nil, err
	}
	for m := range byModule {
		if info[m] == nil {
			info[m] = &scope{assessed: true}
		}
	}
	modules := make([]string, 0, len(info))
	for m := range info {
		modules = append(modules, m)
	}
	sort.Strings(modules)

	items := make([]posture.Item, 0, len(modules))
	for _, m := range modules {
		items = append(items, posture.Item{
			Product:   posture.ProductName(m),
			Module:    m,
			Findings:  byModule[m],
			Assessed:  info[m].assessed,
			ScanState: info[m].recorded,
			Targets:   info[m].targets,
			Unscanned: info[m].unscanned,
		})
	}
	return items, nil
}

// scope is what a database says about a tool beyond its findings.
type scope struct {
	assessed  bool // it has produced a result at some point
	recorded  bool // it stores the outcome of every scan (table scan_status)
	targets   int
	unscanned []posture.Unscanned
}

// ownTable names the table only one tool creates. It identifies a tool that
// has been started but has neither targets nor findings yet.
var ownTable = map[string]string{
	"decoy_deployments": "decoy", "loglight_sources": "loglight",
	"rulehawk_configs": "rulehawk", "dmarc_reports": "dmarcwatch",
}

func readScope(db *sql.DB, path string) (map[string]*scope, error) {
	tables := map[string]bool{}
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		tables[n] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := map[string]*scope{}
	at := func(m string) *scope {
		if out[m] == nil {
			out[m] = &scope{recorded: tables["scan_status"]}
		}
		return out[m]
	}
	// Findings of any status: a resolved one proves a scan just as well.
	if err := each(db, `SELECT module, COUNT(*) FROM findings GROUP BY module`, func(m string, n int) { at(m).assessed = n > 0 }); err != nil {
		return nil, err
	}
	if tables["targets"] {
		if err := each(db, `SELECT module, COUNT(*) FROM targets GROUP BY module`, func(m string, n int) { at(m).targets = n }); err != nil {
			return nil, err
		}
	}
	if tables["scan_status"] {
		if err := readScans(db, at); err != nil {
			return nil, err
		}
		if tables["targets"] {
			if err := readNeverScanned(db, at); err != nil {
				return nil, err
			}
		}
	}
	if len(out) == 0 {
		m := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		for t, own := range ownTable {
			if tables[t] {
				m = own
			}
		}
		at(m)
	}
	return out, nil
}

func each(db *sql.DB, q string, f func(module string, n int)) error {
	rows, err := db.Query(q)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m string
		var n int
		if err := rows.Scan(&m, &n); err != nil {
			return err
		}
		f(m, n)
	}
	return rows.Err()
}

func readScans(db *sql.DB, at func(string) *scope) error {
	rows, err := db.Query(`SELECT module, target, last_success, last_error FROM scan_status ORDER BY module, target`)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := map[string]int{}
	for rows.Next() {
		var m, target, reason string
		var okAt sql.NullTime
		if err := rows.Scan(&m, &target, &okAt, &reason); err != nil {
			return err
		}
		s := at(m)
		seen[m]++
		if okAt.Valid {
			s.assessed = true
		}
		if reason != "" {
			s.unscanned = append(s.unscanned, posture.Unscanned{Target: target, Reason: reason, LastSuccess: okAt.Time})
		}
	}
	for m, n := range seen {
		if s := at(m); s.targets < n {
			s.targets = n
		}
	}
	return rows.Err()
}

// readNeverScanned adds targets without any recorded attempt: added moments
// ago, or while the tool was not running.
func readNeverScanned(db *sql.DB, at func(string) *scope) error {
	rows, err := db.Query(`
SELECT t.module, t.canonical FROM targets t
LEFT JOIN scan_status s ON s.module = t.module AND s.target = t.canonical
WHERE s.target IS NULL ORDER BY t.module, t.canonical`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m, target string
		if err := rows.Scan(&m, &target); err != nil {
			return err
		}
		s := at(m)
		s.unscanned = append(s.unscanned, posture.Unscanned{Target: target, Reason: "no scan recorded yet"})
	}
	return rows.Err()
}

// Discover finds Hexward database files in a directory (non-recursive). Used by
// the "-dir" convenience flag so a single-box deployment needs no per-file list.
func Discover(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if ext := filepath.Ext(name); ext == ".db" || ext == ".sqlite" {
			out = append(out, filepath.Join(dir, name))
		}
	}
	sort.Strings(out)
	return out, nil
}
