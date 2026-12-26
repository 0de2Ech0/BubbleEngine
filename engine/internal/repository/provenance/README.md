# provenance

[Project](history.go) turns local operations into a public chain. A reviewed
publication discloses the release, while private work becomes a checkpoint.
An unknown predecessor is a gap, two children of one predecessor are a fork,
and two meanings for one operation ID conflict. Comparison leaves the input
ledger unchanged.

[Plan and Verify](difference.go) derive the exact difference from the
target and public history. A dependency needs explicit authorization even
when the receiver already holds it. [Inventory checks](inventory.go) bound
both distinct objects and expanded containment paths. [Append](ledger.go)
checks introductions in order. A delivery cannot satisfy a consumer's
[joint publication](batch.go) requirement.

Keep production and tests in memory. The engine root forbids dependencies on
`os`, `store` and `transfer` at this site. Eligibility for proof reuse also
depends on the [verification inputs](../../verify/inputs.go), the selected
source bytes and the toolchain.
