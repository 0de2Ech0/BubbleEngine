package analysis

import (
	"bytes"
	"testing"
)

func TestDecodeViewSeparatesSelectionFromPage(t *testing.T) {
	raw := []byte(`{"version":1,"root":"shop@1","assets":{"shop@1":{"id":"shop"}},"sources":{"shop@1":{}},
        "positions":[{"slot":".","ref":"shop@1","role":"component"}],"files":{},"graph":{"packages":{}},
        "facts":[{"kind":"position"}],"baseline":{"base":"shop@1","head":"private"},"extra":"keep"}`)
	for _, page := range []bool{true, false} {
		v, body, err := DecodeView(raw, page)
		if err != nil || !v.selected || v.head != "private" || (body != nil) != page {
			t.Fatalf("page=%t: selection %t, head %q, error %v", page, v.selected, v.head, err)
		}
		if page && (bytes.Contains(body, []byte("baseline")) || bytes.Contains(body, []byte("private")) || !bytes.Contains(body, []byte(`"extra":"keep"`))) {
			t.Fatalf("page disclosure or lost field: %s", body)
		}
		broken := bytes.Replace(raw, []byte(`"baseline":{`), []byte(`"baseline":[],"other":{`), 1)
		if _, _, err := DecodeView(broken, page); err == nil {
			t.Errorf("page=%t: accepted malformed baseline", page)
		}
	}
}
