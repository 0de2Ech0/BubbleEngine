# store

Publish fixed objects, move the head conditionally and recover incomplete writes.

- `Recover` · `func(string) (any, error)`
- `OpenRepo` · `func(string) (*Repo, error)`

Only [Apply](repo.go) advances the selected root. The durable state record
includes the pending checkout, so [Recover](recovery.go) can finish an
interrupted change. A snapshot contains only the selected closure.

For offline exchange, [ReadConsistent](delivery.go) holds the writer lock
and exposes a detached copy of the committed state. `CommitDelivery` stages
immutable objects, rechecks mutable inputs, then records their first
introduction and receipt together. It has no selection, file plan or grant
parameter. A returned receipt ID means the record is already visible even
if the final flush reports an error. `InitCopy` requires fresh metadata.

Keep container formats, backup scans and two-phase exchange in
[transfer](../transfer/). Keep public history, batch membership and
manifest checks in [provenance](../provenance/). New protocols must use
the storage primitives without gaining a second way to change selections.
