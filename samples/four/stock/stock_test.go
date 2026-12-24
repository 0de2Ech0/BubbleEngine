package stock
import "testing"
func TestTotal(t *testing.T){ if Available()<1 { t.Fatal(Available()) } }
