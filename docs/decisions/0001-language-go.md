# 0001. Language: Go

- Status: Accepted
- Date: 2026-11-27

## Context

Bushi is built by porting selected features from an existing Go CLI (the base project) one by one, instead of forking it or rewriting it.

## Decision

Bushi is written in Go.

## Consequences

- Base-project packages can be ported with minimal changes; behavior and tests come along.
- A single static binary per platform, no runtime to install.
- Any other language would turn every port into a rewrite.
