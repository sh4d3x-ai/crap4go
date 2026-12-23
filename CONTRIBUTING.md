# Contributing to crap4go

## Before you start

Open an issue for anything larger than a small fix, so the behaviour can be
agreed before you write code.

## Build and test

The required tools are listed in the
[Development section of the README](README.md#development). Run the whole gate
before opening a pull request:

```sh
make check
```

CI runs the same command on Linux, macOS and Windows. It also scans the git
history for committed secrets with [gitleaks](https://github.com/gitleaks/gitleaks).
If it finds a real secret, revoke it first: removing the commit is not enough.

## Code rules

- Add a test that fails without your change.
- [docs/contracts/cli.md](docs/contracts/cli.md) defines flags, output and exit
  codes. Update it in the same pull request when behaviour changes.
- Do not add `//nolint`, raise thresholds in `crap4go.yaml`, or lower the
  coverage floor to make the gate pass.
- Output must be deterministic: the same input gives the same bytes.

## Pull requests

- Use [Conventional Commits](https://www.conventionalcommits.org/), for example
  `fix(coverage): handle empty profiles`.
- Keep one topic per pull request and describe how you verified it.
- Contributions are accepted under the [MIT License](LICENSE).
