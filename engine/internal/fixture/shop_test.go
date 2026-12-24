package fixture

import (
	"testing"
)

func TestFixtureKeepsPublicPorts(t *testing.T) {
	db, root := NativeShop()
	if len(db[root].Slots) != 2 {
		t.Fatal("two slots required")
	}
}
