# URL Shortener — Working Agreement

A URL shortener in Go. This repo is read by interviewers, so it optimizes for one
thing: **every line must be explainable by the author, out loud, without notes.**

## Prime Directive

Keep the implementation intentionally small. Code that exists must earn its place.

## Hard Rules

**Do not add, unless it solves a problem that exists right now:**

- Abstractions or interfaces
- New packages
- Middleware
- Configuration frameworks
- Logging frameworks
- Dependency injection frameworks
- Third-party libraries

"We might need it later" is not a real problem. Neither is "this is the standard
pattern." A real problem is one you can state in a sentence, in terms of this
codebase, today.

**Every file must have a clear reason to exist.** If a file's purpose cannot be
stated in one line, it should be merged into another file or deleted.

**Prefer the standard library where practical.** `net/http` and its `ServeMux`
route patterns, `log/slog`, `encoding/json`, `context`, `errors`. A dependency is
justified only when the standard library genuinely cannot do the job — a database
driver, a Redis client. Not a router. Not a config loader. Not a logger.

## Process Rule

**Before implementing each component, explain the design and the tradeoff first,
and wait.** Do not silently make architectural decisions.

An explanation covers:

1. What the component does
2. The alternative that was rejected
3. Why this option won, and what it costs

This applies to every component, including ones that look obvious. If a decision
surfaces mid-implementation that was not covered by an approved explanation, stop
and raise it rather than choosing and moving on.

## The Interview Test

Before any code is considered done, it must pass this question:

> Could the author explain this line to a skeptical interviewer, including why the
> obvious alternative was not chosen?

If the honest answer is no, the code is too clever, too abstract, or copied
without understanding. Simplify it until the answer is yes.

Corollary: a decision with no tradeoff was probably not a decision. If a component
has no cost worth naming, it is likely too trivial to have needed a separate file.

## Stop and Ask

Do not add a dependency, an abstraction, a package, or a feature without asking
first. This holds even when it seems obviously right, and even mid-file. Stop,
state what you want to add and why, and wait for an answer.

## Voice

This code is written by one person — a student — and should read that way.

- Plain names. `code`, `id`, `url`, `svc`. Not `shortCodeIdentifier`,
  not `URLShortenerServiceImpl`.
- Comment where a person would actually stop and leave a note: the modular
  inverse, the 128-bit multiply, why the block size must match the migration.
  Not on `func (s *Service) Shorten(...)` restating its own signature.
- Uneven comment density is correct. A tricky ten-line function may earn three
  comments; an obvious twenty-line one earns none. Uniform commenting is the
  clearest sign that nobody was thinking while writing.
- Straightforward control flow. Early returns, plain `if err != nil`. No
  cleverness that needs a comment to survive.
- Error messages a human types: `"bad url"`, `"code not found"`. Not
  `"failed to validate the provided URL against the expected schema"`.
- No section-divider comment banners, no emoji, no `// Note:` / `// Important:`
  prefixes, no restating the line below in English.
- Do not defend against things that cannot happen. A nil check on a value
  constructed three lines above is noise.

The test: it should read like someone who understood the problem wrote it in an
afternoon and cleaned it up once — not like it was generated.

## Authorship

Every commit is authored solely by Manoj J. Never add a `Co-Authored-By` trailer,
a "Generated with" footer, or any other attribution. Commit messages are written
in that same plain voice — what changed and why, no ceremony.

## Documentation

The README carries a **Decisions** section: each significant choice, its rejected
alternative, and its cost. It also carries a **Deliberately Not Built** section.
Naming what was rejected, and why, is the clearest evidence that a human made the
calls.

Comments explain *why*, not *what*. Go code that needs a comment to say what it
does should be rewritten instead.
