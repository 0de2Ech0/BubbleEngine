package four
import ("testing";"example.org/four/cart")
func TestTotal(t *testing.T) {
    if got:=cart.Total(2); got!=Promised { t.Fatalf("expected %d, got %d",Promised,got) }
}
