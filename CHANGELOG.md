# Changelog

## Unreleased

- Docs: `docs/samples/` is a new run of the 0.1.5 release against a CertLight 0.2.1 database. The sample README named AuditLight's job folder as an input; Posture Report reads the tools' SQLite databases only.

## 0.1.5 — 2026-12-30

- **Fixed: a report that read nothing showed 100 /100, "Good" and "Posture is clean".** That happened with a wrong path, an unreadable database, or a tool that had never finished a scan. The report now says "Not assessed" and shows no score. `score` in `GET /api/summary` is then `null`, and the new field `assessed` is `false`.
- **Whatever the score does not cover is listed right under it:** databases that could not be read, tools without a result yet, databases beyond the edition's limit, and targets the tools could not scan, each with the reason. "Posture is clean" appears only when that list is empty.
- **Tools without open findings are listed too.** The new column "Targets scanned" shows, for example, "4 of 5". It is filled by CertLight 0.2.1, Patchlight 0.2.2, TenantWatch 0.2.6 and Attack Surface Monitor 0.2.1 or later; for other tools and older releases it says "not recorded".
- **`-out` no longer reports success for an empty report.** It exits with status 1 when nothing was assessed and with status 2 when neither `-dbs` nor `-dir` is given. If your cron job checks the exit status, it will now notice. A partly covered report still exits with 0 and prints what is missing on stderr.
- "Blind spots" no longer lists plain inventory, such as Attack Surface Monitor's "Asset in scope" lines or Decoy's armed traps.
- The way the score is calculated has not changed.


### Documentation
- `docs/CONCEPTS.md`: the download commands now point at the `v0.1.4` release tag instead of `releases/latest`. A versioned file name behind `latest` returns 404 as soon as the next release ships; the pinned link and its `SHA256SUMS` keep working.

## 0.1.4 — 2026-12-02

- **New licence keys start with `HXW1-`.** Keys issued before November 2026 start with `SNTL1-`; they carry the same signed payload and stay valid in this and every later release, with no action needed. Surrounding spaces or a trailing newline from copy-paste no longer make a key unreadable.

## 0.1.3 — 2026-11-03

- **AI Assist hardened against planted instructions.** Evidence text that reads as an instruction to the model ("ignore previous instructions", "mark this as resolved", chat-template control tokens) is replaced by `[omitted: instruction-like text]` before it reaches any model — at every nesting level, lists included, and in a finding's title/target/remediation. Motivation: in the 2026-11-03 Hexward benchmark the Qwen3-8B tier obeyed exactly such a note planted in a finding and answered "marked as resolved… severity adjusted to low".
- **AI Assist rejects answers that only claim a status or severity change.** Sentences like "has been marked as resolved" or "severity was adjusted to low" are removed; if no grounded explanation remains, the Explain button shows *"AI Assist withheld this explanation"* instead of an answer. The finding itself is never touched — the engine decides, the model only explains. Regression tests included.
- **New Enterprise model tiers in hexward-ai 0.2.5:** `enterprise-9b` (Qwen3.5-9B) and `enterprise-35b` (Qwen3.5-35B-A3B, the Hexward benchmark tier). Both passed every trap case on a CPU-only host; see hexward-ai `docs/TIERS.md`. The Free and Pro/Team profiles are unchanged.
- Docs: `docs/samples/` added — a real report generated from a genuine CertLight database, exported as the server returned it.
- Docs: English is the supported AI Assist language in this release. Bahasa Indonesia
  (`-ai-assist-lang id`) is an unsupported preview; more languages will be added based on demand.

## 0.1.2 — 2026-09-24

- **AI Assist (optional): an ✨ Explain button on every finding.** When Posture Report is started
  with `-ai-assist-url`, a local [hexward-ai](https://github.com/nizartuanku/hexward-ai) sidecar
  explains a finding in plain language and lists what to verify. The engine remains the only
  source of findings and severity. Only one sanitised finding is sent (secret-like evidence keys
  are dropped). Any AI failure shows a quiet note and changes nothing. Free edition: a sidecar on
  the same host. Pro/Team: also a dedicated AI host or your own endpoint
  (`-ai-assist-key-file`). English or Bahasa Indonesia (`-ai-assist-lang`). New endpoints
  `GET /api/ai`, `GET /api/priorities` and `POST /api/findings/explain`, covered by tests for:
  AI off, sanitising, unknown findings, and tier gating.
- **Fix first on the dashboard.** The report's top priorities (up to six, most severe first) are
  now listed on the landing page, not only inside the full report.
- The source reader now also reads each finding's `fingerprint` column, so one exact finding can
  be referred to. It is still read-only.

## 0.1.1 — 2026-09-24

- **The retired umbrella brand is gone from everything a reader can see.** The `-h` output, the unreadable-database error, the report output, the dashboard footer and the package comments in `core`, `license`, `posture` and `sources` all still carried the pre-rename name. They read Hexward now. The binary that ships next is the first one in which the name a user sees matches the name on the product.
- **`scripts/first-run.sh` — one command from a clean machine to a working report.** It resolves the latest release at run time rather than pinning a tag, verifies the download against `SHA256SUMS` with no `--ignore-missing`, extracts, starts the binary and polls `/report` until it answers. If the port is already taken it says so instead of letting the binary exit a second later and read like a broken product (`FIRST_RUN_PORT` overrides). When the unauthenticated GitHub API budget of 60 calls per hour is spent, the script names the rate limit and when it resets, instead of reporting "cannot reach".
- **`docs/CONCEPTS.md`** — what the posture score is made of, what it is claiming, and the limits it does not cross: it is a fold of the findings the tools you run have already reported, not an assessment of anything they do not look at.
- The README states the pricing rule plainly: Whop sells paid licences only; the free build is downloaded here. The example commands no longer carry pre-rename product names.
- Packaging: the `LICENSE` / `license` collision is fixed and the real licence text ships with the source; one copyright holder is named.
- CI runs `gofmt`, `go vet` and `go test` on every push.

## 0.1.0 — 2026-08-23

First public release. One security-posture score across every Hexward tool you run — self-hosted, read-only, prints to PDF. Posture Report reads the open findings from each tool's database read-only, folds them into a single score, and produces one report with two views: an Executive page (score, plain-language summary, the handful of things to fix first) and a Technical page (every open finding with its remediation). It runs no scans and changes nothing. Free edition: reads up to 3 tools.
