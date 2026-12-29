package inproto

import "testing"

// Chọn khổ giấy: khổ của driver in đủ tem thì giữ, hụt hơn khổ xin riêng thì thôi.
func TestAreaFits(t *testing.T) {
	area := func(w, h int) Area { return Area{InW: w, InH: h} }
	for _, c := range []struct {
		stock, custom Area
		want          bool
	}{
		{area(800, 800), area(800, 775), true},
		{area(800, 800), area(800, 800), true},
		{area(785, 800), area(800, 800), false},
		{area(1000, 1500), area(800, 775), false},
		{area(785, 785), area(800, 775), true},
		{Area{}, area(800, 800), false},
	} {
		if got := c.stock.Fits(c.custom); got != c.want {
			t.Errorf("%+v / %+v: %v", c.stock, c.custom, got)
		}
	}
}
