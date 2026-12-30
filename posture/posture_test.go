package posture

import (
	"testing"
	"time"

	"github.com/nizartuanku/posture-report/core"
)

func f(module, check, title string, sev core.Severity) core.Finding {
	return core.Finding{Module: module, Check: check, Title: title, Severity: sev,
		Remediation: "do the thing", Target: module + ":x", Status: core.StatusOpen}
}

func sample() []Item {
	return []Item{
		{Product: "TenantWatch", Module: "tenantwatch", Findings: []core.Finding{
			f("tenantwatch", "tenant.admin-mfa", "Admin without MFA", core.SeverityHigh),
			f("tenantwatch", "tenant.external-sharing", "Anyone-link sharing", core.SeverityMedium),
			f("tenantwatch", "tenant.manual-review", "Manual review: sign-in activity", core.SeverityInfo),
		}},
		{Product: "CertWatch", Module: "certwatch", Findings: []core.Finding{
			f("certwatch", "tls.expiry", "Cert expiring", core.SeverityLow),
		}},
		{Product: "RuleHawk", Module: "rulehawk", Findings: []core.Finding{
			f("rulehawk", "fw.permissive", "any->any allow", core.SeverityCritical),
		}},
	}
}

func TestBuildScoresAndSorts(t *testing.T) {
	rep := Build("Contoso", sample(), time.Unix(0, 0))
	// penalty = crit25 + high12 + med4 + low1 = 42 → score 58.
	if rep.Score != 58 {
		t.Errorf("score = %d, want 58", rep.Score)
	}
	if rep.Rating != "Needs Attention" {
		t.Errorf("rating = %q", rep.Rating)
	}
	if rep.OpenTotal != 4 {
		t.Errorf("open total = %d, want 4 (info excluded)", rep.OpenTotal)
	}
	if len(rep.ManualReviews) != 1 {
		t.Errorf("manual reviews = %d, want 1", len(rep.ManualReviews))
	}
	// Top priority must be the critical, most-severe first.
	if len(rep.TopPriorities) == 0 || rep.TopPriorities[0].Severity != core.SeverityCritical {
		t.Errorf("top priority should be critical, got %+v", rep.TopPriorities)
	}
	if rep.Counts["critical"] != 1 || rep.Counts["high"] != 1 {
		t.Errorf("counts wrong: %+v", rep.Counts)
	}
}

func TestCleanPosture(t *testing.T) {
	rep := Build("Clean", []Item{{Product: "CertWatch", Module: "certwatch", Assessed: true, ScanState: true, Targets: 2}}, time.Unix(0, 0))
	if rep.Score != 100 || rep.Rating != "Good" {
		t.Errorf("clean posture should score 100/Good, got %d/%s", rep.Score, rep.Rating)
	}
	if rep.OpenTotal != 0 {
		t.Errorf("open total = %d", rep.OpenTotal)
	}
	if len(rep.Warnings) != 0 || rep.Sources[0].Verdict() != "clean" || rep.Sources[0].Scanned() != "2 of 2" {
		t.Errorf("a fully scanned tool must read as clean: %+v", rep)
	}
}

// Up to 0.1.4 a report that read nothing said 100 /100, Good, "Posture is clean".
func TestNothingReadIsNotAHundred(t *testing.T) {
	for name, rep := range map[string]Report{
		"no database":     Build("X", nil, time.Unix(0, 0)),
		"unreadable":      Build("X", nil, time.Unix(0, 0), Unread{"/nope.db", "unable to open database file"}),
		"never scanned":   Build("X", []Item{{Product: "CertLight", Module: "certwatch"}}, time.Unix(0, 0)),
		"every scan dead": Build("X", []Item{{Product: "CertLight", Module: "certwatch", ScanState: true, Targets: 1, Unscanned: []Unscanned{{Target: "a:443", Reason: "refused"}}}}, time.Unix(0, 0)),
	} {
		if rep.Assessed || rep.Rating != NotAssessed || rep.Score == 100 {
			t.Errorf("%s: assessed=%v rating=%q score=%d", name, rep.Assessed, rep.Rating, rep.Score)
		}
		if name != "no database" && len(rep.Warnings) == 0 {
			t.Errorf("%s: no reason given", name)
		}
	}
}

func TestGapsAreNamedNextToAScore(t *testing.T) {
	rep := Build("X", []Item{
		{Product: "CertLight", Module: "certwatch", Assessed: true, ScanState: true, Targets: 3, Unscanned: []Unscanned{{Target: "a:443", Reason: "refused"}}},
		{Product: "Patchlight", Module: "patchlight"},
	}, time.Unix(0, 0), Unread{"/x.db", "gone"})
	if !rep.Assessed || rep.Score != 100 {
		t.Fatalf("one tool did deliver: %+v", rep)
	}
	if len(rep.Warnings) != 3 || len(rep.Unscanned) != 1 || rep.Unscanned[0].Product != "CertLight" {
		t.Fatalf("warnings %q, unscanned %+v", rep.Warnings, rep.Unscanned)
	}
	if got := rep.Sources[0].Scanned() + " / " + rep.Sources[0].Verdict(); got != "2 of 3 / none, 1 not scanned" {
		t.Errorf("source line = %q", got)
	}
}

func TestInventoryIsNotABlindSpot(t *testing.T) {
	rep := Build("X", []Item{{Product: "ASM", Module: "asm", Findings: []core.Finding{
		f("asm", "asm.asset", "Asset in scope: www.example.com", core.SeverityInfo),
		f("asm", "asm.coverage-wildcard", "Coverage limit: *.example.com", core.SeverityInfo),
	}}}, time.Unix(0, 0))
	if len(rep.ManualReviews) != 1 || rep.ManualReviews[0].Check != "asm.coverage-wildcard" || rep.Notes != 1 {
		t.Fatalf("blind spots %+v, notes %d", rep.ManualReviews, rep.Notes)
	}
}

func TestScoreFloorsAtZero(t *testing.T) {
	var many []core.Finding
	for i := 0; i < 10; i++ {
		many = append(many, f("x", "c", "crit", core.SeverityCritical))
	}
	rep := Build("Bad", []Item{{Product: "X", Module: "x", Findings: many}}, time.Unix(0, 0))
	if rep.Score != 0 || rep.Rating != "At Risk" {
		t.Errorf("10 crits should floor score to 0/At Risk, got %d/%s", rep.Score, rep.Rating)
	}
}

func TestProductName(t *testing.T) {
	if ProductName("tenantwatch") != "TenantWatch" || ProductName("asm") != "Attack Surface Monitor" {
		t.Error("known module names wrong")
	}
	if ProductName("newthing") != "Newthing" {
		t.Errorf("unknown module fallback wrong: %q", ProductName("newthing"))
	}
}
