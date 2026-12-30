// Package posture is the intelligence of Posture Report: it takes the open
// findings from every Hexward tool a company runs (TLS, attack surface,
// canaries, CVEs, firewall, logs, DMARC, tenant posture, …) and folds them into
// one executive picture — a single security posture score, the handful of
// things to fix first, and the blind spots worth reviewing by hand. It is a
// pure aggregator: feed it findings, get a Report. No I/O, fully testable.
package posture

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/nizartuanku/posture-report/core"
)

// Item is one source tool's contribution: its open findings.
type Item struct {
	Product  string // display name, e.g. "CertLight"
	Module   string // module id, e.g. "certwatch"
	Findings []core.Finding

	// Assessed: the tool has produced at least one result, now or earlier. A
	// tool that was installed but never finished a scan has nothing to say
	// about posture, and its empty list is not good news.
	Assessed bool
	// ScanState: the tool records which targets it managed to scan. Older
	// releases do not; then Targets and Unscanned are unknown, not zero.
	ScanState bool
	Targets   int
	Unscanned []Unscanned
}

// Unscanned is one target whose last scan did not complete.
type Unscanned struct {
	Product, Target, Reason string
	LastSuccess             time.Time // zero = never scanned
}

// Unread is a connected database that contributed nothing to the report.
type Unread struct {
	Path, Reason string
}

// ProductSummary is one tool's line in the report's source table.
type ProductSummary struct {
	Product string
	Module  string
	Counts  map[string]int
	Open    int

	Assessed  bool
	ScanState bool
	Targets   int
	Unscanned int
}

// Scanned says, for the source table, how much of the tool's scope was looked at.
func (s ProductSummary) Scanned() string {
	switch {
	case !s.Assessed && s.ScanState && s.Targets > 0:
		return fmt.Sprintf("0 of %d", s.Targets)
	case !s.Assessed:
		return "no result yet"
	case !s.ScanState:
		return "not recorded"
	}
	return fmt.Sprintf("%d of %d", s.Targets-s.Unscanned, s.Targets)
}

// Verdict is the word shown when a tool has no open findings.
func (s ProductSummary) Verdict() string {
	switch {
	case !s.Assessed:
		return "not assessed"
	case s.Unscanned > 0:
		return fmt.Sprintf("none, %d not scanned", s.Unscanned)
	case !s.ScanState:
		return "none open"
	}
	return "clean"
}

// Report is the whole combined picture.
type Report struct {
	Title         string
	GeneratedAt   time.Time
	Sources       []ProductSummary
	Counts        map[string]int
	OpenTotal     int
	Assessed      bool   // false = nothing to score; Score and Rating carry no meaning
	Score         int    // 0..100
	Rating        string // Good | Fair | Needs Attention | At Risk | Not assessed
	TopPriorities []core.Finding
	ManualReviews []core.Finding
	AllFindings   []core.Finding // severity-sorted, for the technical model
	Notes         int            // informational inventory notes, counted but not listed
	Unscanned     []Unscanned
	Unread        []Unread
	Warnings      []string // why the score covers less than what is connected
	Empty         bool
}

// severity weights for the posture score. Critical dominates; info never
// penalises (info is context / manual-review, not a live problem).
var weight = map[core.Severity]int{
	core.SeverityCritical: 25,
	core.SeverityHigh:     12,
	core.SeverityMedium:   4,
	core.SeverityLow:      1,
	core.SeverityInfo:     0,
}

func rank(s core.Severity) int {
	switch s {
	case core.SeverityCritical:
		return 4
	case core.SeverityHigh:
		return 3
	case core.SeverityMedium:
		return 2
	case core.SeverityLow:
		return 1
	default:
		return 0
	}
}

// isInventory marks info notes that describe what exists, not what could not be
// assessed: they are neither a problem nor a blind spot.
func isInventory(f core.Finding) bool {
	if f.Severity != core.SeverityInfo {
		return false
	}
	switch f.Check {
	case "asm.asset", "trap.armed", "dmarc.policy":
		return true
	}
	return false
}

// isManualReview marks the honest "couldn't assess this — review by hand" notes
// the tools emit (info severity, check ending in manual-review). They are shown
// as blind spots, not counted as live findings or scored against.
func isManualReview(f core.Finding) bool {
	if isInventory(f) {
		return false
	}
	return f.Severity == core.SeverityInfo ||
		strings.Contains(f.Check, "manual-review") ||
		strings.Contains(strings.ToLower(f.Title), "manual review")
}

// Build folds the per-tool items into one report as of now. unread lists the
// connected databases that could not be used.
func Build(title string, items []Item, now time.Time, unread ...Unread) Report {
	if strings.TrimSpace(title) == "" {
		title = "Security Posture"
	}
	rep := Report{
		Title:       title,
		GeneratedAt: now,
		Counts:      map[string]int{},
		Unread:      unread,
	}

	penalty := 0
	for _, it := range items {
		sum := ProductSummary{
			Product: it.Product, Module: it.Module,
			Counts:   map[string]int{},
			Assessed: it.Assessed || len(it.Findings) > 0, ScanState: it.ScanState,
			Targets: it.Targets, Unscanned: len(it.Unscanned),
		}
		rep.Assessed = rep.Assessed || sum.Assessed
		for _, u := range it.Unscanned {
			u.Product = it.Product
			rep.Unscanned = append(rep.Unscanned, u)
		}
		for _, f := range it.Findings {
			if isInventory(f) {
				rep.Notes++
				continue
			}
			if isManualReview(f) {
				rep.ManualReviews = append(rep.ManualReviews, f)
				continue
			}
			sum.Counts[string(f.Severity)]++
			sum.Open++
			rep.Counts[string(f.Severity)]++
			rep.OpenTotal++
			rep.AllFindings = append(rep.AllFindings, f)
			penalty += weight[f.Severity]
		}
		rep.Sources = append(rep.Sources, sum)
	}

	// Score: start at 100, subtract the (capped) weighted penalty.
	if penalty > 100 {
		penalty = 100
	}
	rep.Score = 100 - penalty
	rep.Rating = ratingFor(rep.Score)
	if !rep.Assessed {
		rep.Score, rep.Rating = 0, NotAssessed
	}
	rep.Warnings = warnings(rep)

	// Severity-sorted views.
	sort.SliceStable(rep.AllFindings, func(i, j int) bool {
		return rank(rep.AllFindings[i].Severity) > rank(rep.AllFindings[j].Severity)
	})
	// Top priorities: the most severe handful.
	for _, f := range rep.AllFindings {
		if len(rep.TopPriorities) >= 6 {
			break
		}
		rep.TopPriorities = append(rep.TopPriorities, f)
	}

	rep.Empty = len(items) == 0
	return rep
}

// NotAssessed is the rating of a report that has nothing to rate.
const NotAssessed = "Not assessed"

// warnings lists, in the order that matters, why the score covers less than
// what is connected. An empty list is what "clean" may be said on.
func warnings(rep Report) []string {
	var out []string
	if n := len(rep.Unread); n > 0 {
		out = append(out, fmt.Sprintf("%d connected %s not in this report.", n, plural(n, "database is", "databases are")))
	}
	var idle []string
	for _, s := range rep.Sources {
		if !s.Assessed {
			idle = append(idle, s.Product)
		}
	}
	if len(idle) > 0 {
		out = append(out, "No scan result yet from "+strings.Join(idle, ", ")+".")
	}
	if n := len(rep.Unscanned); n > 0 {
		out = append(out, fmt.Sprintf("%d %s could not be scanned. The score knows nothing current about %s.", n, plural(n, "target", "targets"), plural(n, "it", "them")))
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func ratingFor(score int) string {
	switch {
	case score >= 85:
		return "Good"
	case score >= 70:
		return "Fair"
	case score >= 50:
		return "Needs Attention"
	default:
		return "At Risk"
	}
}

// ProductName maps a Hexward module id to its display name. Unknown modules
// fall back to a title-cased id so a new tool still renders sensibly.
func ProductName(module string) string {
	switch module {
	case "certwatch", "certlight":
		return "CertLight"
	case "asm":
		return "Attack Surface Monitor"
	case "decoy":
		return "Decoy"
	case "patchlight":
		return "Patchlight"
	case "rulehawk":
		return "RuleHawk"
	case "loglight":
		return "Loglight"
	case "dmarcwatch":
		return "DmarcWatch"
	case "ruleforge":
		return "RuleForge"
	case "tenantwatch":
		return "TenantWatch"
	case "":
		return "Unknown"
	default:
		return strings.ToUpper(module[:1]) + module[1:]
	}
}
