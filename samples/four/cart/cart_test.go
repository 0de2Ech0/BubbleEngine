package cart
import "testing"
func TestTotal(t *testing.T){ if Total(2)<=0 { t.Fatal(Total(2)) } }
