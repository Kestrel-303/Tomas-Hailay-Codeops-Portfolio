# Final verification and freeze checklist

After the freeze, only fixes to failing checks go in. No features, and
no refactors. Each line names the command that proves it. All lines were
ticked at tag `v1.0-capstone`.

## 1. Code gate

- [x] `gofmt -l .` prints nothing.
- [x] `go vet ./...` prints nothing.
- [x] `go build ./...` succeeds.
- [x] `go test -race -count=1 ./...` passes in `golang:1.22`. It covers
      9 packages, including the 105-cell permission matrix.
- [x] `go test -count=3 ./...` passes, so there are no flaky tests.
- [x] `make verify` reports `verify: all checks passed`.

## 2. Security

- [x] `make audit` passes 14 of 14:
  - S1–S9: headers, CORS, tokens, cross-user 404, role matrix, mass
    assignment, 413, `per_page` cap, 429.
  - C1–C5: ownership on path IDs, one status writer, snake_case log keys,
    no hard-coded URLs or ports, every env var documented.
- [x] `go run ./cmd/inventory -dir <capstone>` in this folder: all five
      checks pass.
- [x] No secrets in the repository. `git ls-files` shows `.env.example`
      only, and it has no real values.
- [x] `.gitignore` covers `.env`, `bin/`, `*.exe`, upload folders and
      coverage files.

## 3. Contract

- [x] `make api-test`: Newman runs 99 collection requests (128 executed,
      counting the rate-limit loop) with 165 assertions and 0 failures.
- [x] `docs/swagger.json` and `docs/swagger.yaml` match the route table.
      `TestSwaggerMatchesRoutes` checks this.
- [x] The README endpoint table, env table and permission matrix were
      checked against the inventory output: 21, 38 and 8 actions.

## 4. Fresh clone

- [x] `git clone` into an empty folder, then `go vet`, `go build` and
      `go test` all pass with no extra setup.
- [x] `make run` serves `/v1/health` with demo data on port 8080.
- [x] `.env.example` lists exactly the 38 variables that `config.go`
      reads.

## 5. Repository hygiene

- [x] Commits follow Conventional Commits (`feat:`, `fix:`, `docs:`,
      `test:`, `chore:`).
- [x] `git status` is clean.
- [x] Line endings are normalised to LF by `.gitattributes`.
- [x] Tag `v1.0-capstone` is annotated and points at the verified commit.

## 6. Hand-over

- [x] `docs/DEMO.md` steps 1–3 and 5–7 rehearsed against a live server. The step 4 stream behaviour is covered by `TestOrderStreamPushesStatusChanges`.
- [x] `docs/REVIEW.md` answers prepared, each with a file or test as
      proof.
- [x] Known limitations and out-of-scope decisions are written in the
      README.
