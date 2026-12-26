package transfer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/provenance"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/tree"
)

// Transfer containers evolve separately from repository and snapshot format
// 2. Canonical JSON and explicit budgets make the byte count and confirmation
// repeatable. No compression, external resources, hooks or executable loaders.
const (
	transferVersion = 1
	maxPacket       = 128 << 20
)

type packet struct {
	Version  int             `json:"version"`
	Kind     string          `json:"kind"`
	Body     json.RawMessage `json:"body"`
	Checksum string          `json:"sha256"`
}

func pack(kind string, value any) []byte {
	data := model.Encode(value)
	return model.Encode(packet{transferVersion, kind, data, model.Digest(data)})
}

func unpack(raw []byte, kind string, out any) error {
	if len(raw) > maxPacket {
		return fmt.Errorf("transfer exceeds %d bytes", maxPacket)
	}
	var p packet
	if err := model.Decode(raw, &p); err != nil {
		return fmt.Errorf("invalid %s container: %w", kind, err)
	}
	if p.Kind != kind || p.Version != transferVersion {
		return fmt.Errorf("unsupported %s version %d, expected %s version %d; keep the original package", p.Kind, p.Version, kind, transferVersion)
	}
	if p.Checksum != model.Digest(p.Body) {
		return fmt.Errorf("%s checksum mismatch", kind)
	}
	if err := model.Decode(p.Body, out); err != nil {
		return fmt.Errorf("%s body: %w", kind, err)
	}
	if !bytes.Equal(raw, model.Encode(p)) || !bytes.Equal(p.Body, model.Encode(out)) {
		return fmt.Errorf("noncanonical %s, use original bytes", kind)
	}
	return nil
}

// Only a separately trusted digest can bind this input to an expected sender.
// The embedded checksum alone establishes consistency, never authorship.
func readPacket(file, kind, pin string, out any) ([]byte, error) {
	raw, err := boundedFile(file, maxPacket)
	if err != nil {
		return nil, err
	}
	if pin != "" && model.Digest(raw) != pin {
		return nil, fmt.Errorf("unexpected %s digest; check the source and original bytes", kind)
	}
	if err = unpack(raw, kind, out); err != nil {
		return nil, err
	}
	return raw, nil
}

func boundedFile(file string, limit int64) ([]byte, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: expected a regular file, no links", file)
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%s exceeds budget of %d bytes", file, limit)
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) || !actual.Mode().IsRegular() {
		return nil, fmt.Errorf("%s changed during read", file)
	}
	// The size is already bounded. Reserve one extra byte to distinguish
	// an exact read from a file that grew after the first stat.
	data := make([]byte, info.Size()+1)
	n, err := io.ReadFull(f, data)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if int64(n) != info.Size() {
		return nil, fmt.Errorf("%s changed during read", file)
	}
	return data[:n:n], nil
}

func (r source) writePacket(file string, data []byte) error {
	if len(data) > maxPacket {
		return fmt.Errorf("transfer exceeds %d bytes", maxPacket)
	}
	dest, err := tree.Outside(r.Dir, file)
	if err != nil {
		return err
	}
	if err = outsideMetadata(filepath.Dir(dest)); err != nil {
		return err
	}
	return tree.SaveNew(dest, data, 0600)
}

func outsideMetadata(dir string) error {
	for {
		if strings.EqualFold(filepath.Base(dir), ".bubble") {
			return fmt.Errorf("choose a destination outside metadata")
		}
		if _, err := os.Lstat(filepath.Join(dir, ".bubble")); !os.IsNotExist(err) {
			return fmt.Errorf("choose a destination outside a BE workspace")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

type origin struct {
	Source    string      `json:"source"`
	Format    int         `json:"format"`
	Generator string      `json:"generator"`
	Platform  emit.Target `json:"platform"`
}

func identify(s store.State, version string) origin {
	return origin{s.History[0].Op, s.Format, version, emit.Host}
}
func (o origin) check() error {
	if ok, err := store.Readable(o.Format); err != nil || !ok {
		return fmt.Errorf("unsupported repository format %d, use a compatible BE version and keep the package", o.Format)
	}
	if _, _, err := o.Platform.Pair(); err != nil {
		return err
	}
	if !provenance.ValidHex(o.Source, 32) || o.Generator == "" || len(o.Generator) > 128 {
		return fmt.Errorf("invalid source library or generator")
	}
	return nil
}

// Only a scoped read from store supplies the input catalog.
type source struct{ store.Reading }

func (r source) meta(name string) string { return filepath.Join(r.Dir, ".bubble", name) }

// Never use cached DB entries to vouch for a baseline. Re-read even the
// unselected releases named by the index and verify their exact bytes.
func (r source) readCatalog(refs []string) (model.Catalog, error) {
	db := model.Catalog{}
	if len(refs) > provenance.MaxEntries {
		return nil, fmt.Errorf("too many objects")
	}
	var n int64
	for _, ref := range refs {
		if !r.State.Released(ref) || !provenance.FullReference(ref) {
			return nil, fmt.Errorf("unpublished or invalid ref %q", ref)
		}
		file, err := r.ObjectPath(ref)
		if err != nil {
			return nil, err
		}
		raw, err := boundedFile(file, min(provenance.MaxObject, provenance.MaxContents-n))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", ref, err)
		}
		var b model.Bubble
		if model.Decode(raw, &b) != nil || b.ID+"@"+model.Digest(raw) != ref || !bytes.Equal(raw, model.Encode(b)) {
			return nil, fmt.Errorf("corrupt object %s", ref)
		}
		db[ref] = b
		n += int64(len(raw))
	}
	return db, nil
}
