# Security policy

## Reporting a vulnerability

Please report security problems privately, not in a public issue: use GitHub's
**Security → Report a vulnerability** on this repository. Include what you found, how
to reproduce it, and the version (`/api/v1/version`). You will get an answer within a few
working days, and a fix or a plan within about two weeks for anything serious.

## What is covered

The server (`gsd`), the web UI it serves, the container image, and the example
deployment files in `deploy/`. The demo stack (`make demo`) uses public, fixed secrets on
purpose and is not for production.

## Supported versions

The latest release. Fixes are released as a new patch version; upgrade instructions are in
the [operator guide](docs/operator-guide.md#upgrading).

## For operators

The [operator guide](docs/operator-guide.md#security) describes what protects what, the
rate limits, and a hardening checklist. Dependency advisories are checked in CI
(`govulncheck` and `npm audit`).
