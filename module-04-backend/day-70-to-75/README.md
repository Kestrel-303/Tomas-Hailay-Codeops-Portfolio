# Days 70–75: Capstone integration, freeze and review

These days turn four weeks of separate exercises into one shipped
project, the **Addis Eats API** capstone repository. This folder holds
the tool written to audit that project, plus the documents produced
along the way.

| Day | Topic | Where |
|---|---|---|
| 70 | Capstone integration audit | `cmd/inventory`, `internal/audit` |
| 71 | Capstone design document | `DESIGN.md` |
| 72–74 | Build I–III consolidation notes | `BUILD-NOTES.md` |
| 75 | Final verification and freeze | `FREEZE-CHECKLIST.md` |
| 75 | Demo script | `DEMO.md` |
| 75 | Review and assessment prep | `REVIEW.md` (seven questions, decisions and trade-offs) |

## The integration audit tool

`inventory` reads a project's Go source with `go/parser`. It does not
run the project. From the source it lists:

- **Endpoints:** every `{method, path, ..., action}` entry in the route
  table.
- **Global middleware:** the arguments to `chain(mux, ...)`, in order.
- **Interfaces:** every exported interface under `internal/`, with its
  method count.
- **Environment variables:** every string literal passed to the config
  helpers in `cmd/api/config.go`.

It then runs five coherence checks:

| Check | Fails when |
|---|---|
| `path-ids-checked` | a handler reads `r.PathValue("id")` without calling an ownership method (`-own`), and is not listed as a public read (`-public`) |
| `status-only-in-errors-go` | `WriteHeader` or `http.Error` appears outside `cmd/api/errors.go` |
| `log-keys-snake-case` | an slog attribute key is not `snake_case` |
| `no-hardcoded-urls-or-ports` | an `http://`, `https://` or `:NNNN` literal appears outside `config.go` and tests |
| `env-vars-documented` | an env var read in `config.go` is missing from the docs files (`-docs`) |

```bash
go run ./cmd/inventory -dir ../day-57-to-63
go run ./cmd/inventory -dir /path/to/addis-eats-api -public getDish,getImage,swaggerJSON,swaggerYAML
```

Exit codes:

| Code | Meaning |
|---|---|
| 0 | every check passed |
| 1 | at least one check failed |
| 2 | bad flags or unreadable project |

Output is Markdown, so it can be pasted into a review.

### Result on the capstone at `v1.0-capstone`

| Item | Count |
|---|---|
| Endpoints | 21 |
| Global middleware | 6: recoverer, requestID, accessLog, securityHeaders, cors, rateLimit |
| Interfaces | 7: `ai.Classifier`, `menu.Store`, `notify.Notifier`, `order.ComplaintStore`, `order.Store`, `storage.Store`, `user.Store` |
| Environment variables | 38 |
| Coherence checks | all five PASS |

The same tool on `../day-57-to-63` finds 15 endpoints, 7 middleware,
3 interfaces and 14 variables, and every check passes there too.

The capstone also runs the same ideas as grep checks C1–C5 in
`scripts/audit.sh`. Writing them a second time over the syntax tree
showed that the grep versions were not missing anything.

## Tests

`internal/audit/testdata` holds two small fake projects:

- **`good`** passes every check.
- **`bad`** breaks each check once:
  - an unchecked path ID
  - a stray `WriteHeader`
  - a camelCase log key
  - a hard-coded port
  - an undocumented variable

The tests assert both results, plus the public-read exemption and a
missing root.

```bash
gofmt -l .          # prints nothing
go vet ./...        # prints nothing
go build ./...
go test -race ./...
```
