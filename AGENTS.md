# Inference gateway

Keep shared project instructions here. [CLAUDE.md](CLAUDE.md) imports this file
for Claude Code. See [README.md](README.md) for developer setup.

## Git workflow

- Start each new change on a fresh branch based on the latest `origin/main`.
- Verify and commit the changes on that branch, run `make scan-secrets`,
  then push the branch and open a pull request targeting `main`.
- Never commit or push directly to `main`. Keep follow-up fixes on the
  existing pull request branch.

## Go toolchain

Run commands from the repository root. In each new local shell, select the
project toolchain with GVM before running Go commands.

```sh
gvm use go1.27.5
go version
go list -m
```

If the shell does not recognise `gvm`, run `source "$HOME/.gvm/scripts/gvm"`
first. Keep the selection local to the shell. Verify that Go reports
`go1.27.5` and the module is `github.com/chiranjeet-baruah/inference-gateway`.

## Engineering

- Check the current code and tests before assuming a feature exists. State
  material assumptions and explain trade-offs that affect reliability or cost.
- Prefer idiomatic Go and the standard library. Add packages and dependencies
  when a concrete requirement justifies them.
- Propagate request cancellation and deadlines to upstream calls. Avoid
  retries that could duplicate billable work or restart a partial stream.
- Keep credentials and inference payloads out of logs. Use synthetic data
  in test fixtures.

## Verification

- Format changed Go files with `gofmt` and add regression tests for bug fixes.
- Once Go packages exist, run `go test ./...`, `go vet ./...` and
  `go build ./...` after code changes. Run `go test -race ./...` for
  concurrency changes.
- Use `net/http/httptest` to exercise upstream behaviour without live provider
  credentials. Report which checks ran and any gaps in verification.
