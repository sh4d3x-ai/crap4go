# Security policy

## Reporting a vulnerability

Do not open a public issue for a security problem. Report it privately: open the
repository's **Security** tab and choose **Report a vulnerability**
([direct link](https://github.com/sh4d3x-ai/crap4go/security/advisories/new)).

Include the crap4go version, your platform, the steps to reproduce and the
impact you expect.

## Supported versions

Only the latest release receives fixes.

## Note on `--run-tests`

`--run-tests` executes `go test` on the analyzed module, which runs that
module's code. Do not use it on code you do not trust.
