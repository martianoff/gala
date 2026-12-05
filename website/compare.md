---
layout: default
title: "Compare GALA — vs Go, Borgo, Lisette, samber/lo and fp-go"
description: "How GALA compares with plain Go, other languages that compile to Go (Borgo, Lisette), and functional Go libraries (samber/lo and mo, IBM fp-go). Side-by-side code and honest trade-offs."
keywords: "gala comparison, compile to go language, go alternative language, borgo alternative, lisette vs gala, samber lo alternative, fp-go alternative, functional programming go, golang sum types"
permalink: /compare/
last_modified_at: 2026-12-05
---

<div class="breadcrumb">
  <a href="{{ '/' | relative_url }}">Home</a> &raquo; Compare
</div>

# Compare GALA

GALA is a language that compiles to Go. There are three ways Go developers usually get sum types, pattern matching and `Option`-style error handling, and each comparison below answers a different question.

## GALA vs plain Go

**[GALA vs Go]({{ '/vs-go/' | relative_url }})** — the same programs written both ways: sealed types against marker interfaces and type switches, `match` against `switch`, `Option`/`Try` against `nil` and `(T, error)`. Start here if you are deciding whether a second language is worth it at all.

## GALA vs other languages that compile to Go

- **[GALA vs Lisette]({{ '/vs-lisette/' | relative_url }})** — a Rust-flavored language for the Go runtime. Compares syntax lineage, type inference, Go interop and tooling.
- **[GALA vs Borgo]({{ '/vs-borgo/' | relative_url }})** — the earlier Rust-syntax language for Go. Compares maintenance, licensing, dependency management and the standard library.

## GALA vs functional Go libraries

- **[GALA vs samber/lo and mo]({{ '/vs-samber-lo/' | relative_url }})** — the most popular way to get `Map`/`Filter` and `Option` in plain Go, set against the same code as language features.
- **[GALA vs IBM fp-go]({{ '/vs-fp-go/' | relative_url }})** — a full functional-programming vocabulary as a Go library, set against the same ideas with language syntax.

A library keeps you in plain Go with no extra toolchain; a language can check things a library cannot, such as exhaustive matching on a sealed type. Each page shows both sides and says when to pick the alternative.

## Still deciding?

- **[Why GALA?]({{ '/docs/why-gala/' | relative_url }})** — the design goals and the trade-offs, in one page.
- **[Performance]({{ '/performance/' | relative_url }})** — measured build time and memory for recent releases.
