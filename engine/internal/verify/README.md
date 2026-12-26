# verify

Plan checks, invoke Go and replay evidence. The `verification/events` provider parses fresh and replayed streams through the same `Parse` port. Only a fresh execution supplies observations.

- `Targets` · `func(emit.View, string) ([]string, error)`
- `TestResults` · `func([]byte, bool) (Verification, error)`
