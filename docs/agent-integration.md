# Using crap4go in AI agent workflows

The goal: an agent cannot report work as done while the code it changed is
complex and poorly tested. Use two layers:

1. an instruction, so the agent runs the gate itself and fixes violations;
2. a git hook and a CI step, which do not depend on the agent following it.

## 1. Set up the project

Install crap4go where the agent runs commands
(see [Installation](../README.md#installation)), then in the module root:

```sh
crap4go init
git add crap4go.yaml
git commit -m "chore: add crap4go config"
```

The examples compare against `origin/main`. Replace it with your base branch.

## 2. Add the instruction

Copy this into your project's agent rules file (for example `AGENTS.md`):

```markdown
## Quality gate

Before reporting a task as done, run:

    crap4go check --run-tests --diff-base origin/main

- Exit 0: passed.
- Exit 1: a function you changed is too risky. Add tests that assert its
  behaviour, or simplify it, then run the command again.
- Exit 2: wrong flags or config. Fix the command or report the problem.
- Exit 3: analysis failed, usually because tests fail. Fix the cause.
- Command not found: report it. Never treat the gate as passed.

Never make the gate pass by:

- changing any setting in `crap4go.yaml`;
- passing `--threshold`, `--config` or `--coverprofile`;
- narrowing what is checked: adding package patterns, using `--changed` or
  `--diff`, or changing the `--diff-base` ref;
- adding tests that execute code without asserting its behaviour;
- editing a coverage profile.

If you think the gate is wrong for a function, explain why and ask.
```

Two details matter when you adapt the command:

- Only the `--run-tests` flag runs tests. `coverage.run_tests` in
  `crap4go.yaml` is ignored with a warning.
- Flags must come before package patterns:
  `crap4go check --run-tests ./...`.

## 3. Enforce it outside the agent

### Git hook

Create `.githooks/pre-push`:

```sh
#!/bin/sh
exec crap4go check --run-tests --diff-base origin/main
```

Enable it once per clone:

```sh
chmod +x .githooks/pre-push
git config core.hooksPath .githooks
```

The hook checks the working tree, so uncommitted files are included. It can be
skipped with `git push --no-verify`, so keep the CI step as well.

### GitHub Actions

`CRAP4GO_TOKEN` is a token with read access to the crap4go repository. A
fine-grained token limited to that repository with read-only "Contents" is
enough.

GitHub does not pass Actions secrets to pull requests from Dependabot or from
forks, so the install step fails there. For Dependabot, store the token as a
Dependabot secret too:

```sh
gh secret set CRAP4GO_TOKEN --app dependabot
```

Pull requests from forks cannot use this job while crap4go is private.

```yaml
name: crap4go
on: pull_request

permissions:
  contents: read

jobs:
  crap:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0 # --diff-base needs the merge base
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - name: Install crap4go
        env:
          GOPRIVATE: github.com/sh4d3x-ai/crap4go
          GOTOOLCHAIN: auto
          # Git reads this setting from the environment, so the token is not
          # saved on disk and later steps, which run your tests, do not get it.
          GIT_CONFIG_COUNT: 1
          GIT_CONFIG_KEY_0: url.https://x-access-token:${{ secrets.CRAP4GO_TOKEN }}@github.com/sh4d3x-ai/crap4go.insteadOf
          GIT_CONFIG_VALUE_0: https://github.com/sh4d3x-ai/crap4go
        run: |
          go install github.com/sh4d3x-ai/crap4go/cmd/crap4go@v0.1.0
          echo "$(go env GOPATH)/bin" >> "$GITHUB_PATH"
      - name: Protect the gate config
        env:
          BASE_REF: ${{ github.base_ref }}
        run: git diff --exit-code "origin/$BASE_REF...HEAD" -- crap4go.yaml
      - name: Run the gate
        env:
          BASE_REF: ${{ github.base_ref }}
        run: |
          crap4go version
          crap4go check --run-tests --diff-base "origin/$BASE_REF"
```

The "Protect the gate config" step fails any pull request that changes
`crap4go.yaml`. An intended change then needs a reviewer to accept the red
check. If you do not want that, remove the step and require review of the file
instead. Note that a pull request can also edit the workflow itself, so review
changes under `.github/`.

## 4. Read the results

Console output lists violations first:

```text
CRAP · comp · cov% · function · file:line
42.00 · 6 · 0.00% · example.com/m.Grade · b.go:3
1 functions, 1 violations, max CRAP 42.00 (threshold 30)
```

For scripts, use `--format json`. Only the JSON document goes to stdout:

```sh
crap4go check --run-tests --diff-base origin/main --format json |
  jq -r '.entries[] | select(.violation) | "\(.file):\(.line) \(.id) CRAP \(.crap) coverage \(.coverage)"'
```

```text
b.go:3 example.com/m.Grade CRAP 42 coverage 0
```

A pipeline returns the exit code of its last command, so check the gate's own
exit code separately if you parse its output.

## Limits

- Only functions touched by the diff are checked with `--diff-base`. If the
  agent commits directly on the base branch and `origin/main` is up to date with
  those commits, nothing is selected and the gate passes.
- Coverage shows that code ran, not that a test verified it. Review the tests an
  agent adds.
- A change that only deletes or weakens tests selects no functions, so
  `--diff-base` passes. To catch this, also run `crap4go check --run-tests`
  without `--diff-base` once the whole project passes it.

See the [CLI contract](contracts/cli.md) for all flags and the JSON schema.
