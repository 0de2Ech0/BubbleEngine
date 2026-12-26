# transfer

[Containers](transport.go) bound and validate the wire representation.
[Private archives](archive.go) distinguish selected files from drafts,
deletions and extra files. [Restore](restore.go) checks a sibling staging
directory before installation. Notes stay historical, identity profiles
stay external and the new machine starts with no active proofs.

[Bundle](bundle.go) computes a scoped difference with
[provenance](../provenance/). [Receive](receive.go) verifies the baseline,
package, trust pins and confirmation under the recipient's writer lock.
Only [CommitDelivery](../store/delivery.go) makes new releases visible.
The receiver decides separately whether to adopt them.

See the [offline procedure](../../../docs/rebuild.md#向另一已有库交付) and
the [process interruption tests](delivery_test.go).
