package gamedesign

import (
	"fmt"
	"math/rand/v2"
	"slices"
)

const (
	legacyGenerator  = "diner-v1"
	currentGenerator = "diner-v2"
	blankVariant     = 3
)

// layout moves whole seating groups, preserving their internal clearances.
// Coordinates are sampled on a 5 cm grid inside disjoint service and seating
// zones. Use an explicitly seeded PCG, never the process-wide random source.
func layout(variant int, seed uint32) (Room, string) {
	if variant == blankVariant {
		return Room{12, 8, Door{5, 8, 2}, "m", 1, "top-left", "clear-centre-v1", []Prop{}}, "An empty room with a clear path to the entrance."
	}
	r := furnish(variant, seed)
	rng := rand.New(rand.NewPCG(uint64(seed), uint64(variant)+1))
	grid := func(lo, hi int) float64 { return float64(lo+rng.IntN(hi-lo+1)) / 20 }
	// The anchor precedes its seats in each template. Move the whole group
	// relative to that anchor, whether the original seed shifted it or not.
	group := func(id string, x, y float64) {
		i := slices.IndexFunc(r.Items, func(p Prop) bool { return p.ID == id })
		a := r.Items[i]
		size := 1
		switch a.Type {
		case "prop.table":
			if variant == 0 {
				size = 5
			}
		case "prop.bar.counter":
			size = 4
		case "prop.sofa.booth":
			size = 2
		}
		for j := i; j < i+size; j++ {
			p := &r.Items[j]
			p.X, p.Y = round(x+p.X-a.X), round(y+p.Y-a.Y)
		}
	}
	switch variant {
	case 0:
		// A staggered pair or a bank of tables opposite a service counter.
		if seed%3 == 0 {
			group("bar", grid(33, 172), grid(6, 12))
			group("west", grid(9, 64), grid(59, 96))
			group("east", grid(140, 186), grid(61, 110))
			return r, summaries[0]
		}
		seat, service := 0., 6.75
		if seed%3 == 2 {
			seat, service = service, seat
		}
		group("bar", service+grid(10, 48), grid(39, 98))
		group("west", seat+grid(32, 58), grid(35, 46))
		group("east", seat+grid(12, 55), grid(105, 118))
		group("fern", service+grid(14, 75), 6.8)
		return r, "Two family tables line one side. A separate counter faces the open floor."
	case 1:
		group("bar", grid(33, 172), grid(6, 11))
		group("fern", .35, 1.35)
		for side, left := range []float64{0, 6.75} {
			for row, y := range []float64{2.2, 5.05} {
				id := fmt.Sprintf("bay-%d-%d", side, row)
				x := left + grid(6, 44)
				y += grid(0, 8)
				group(id, x, y)
				// Alternate facing across the service lane and within each bank.
				if (int(seed%4)+side+row)%2 == 1 {
					group(id, x, y+1.15)
					group(id+"-table", x+.3, y)
				}
			}
		}
		return r, "Four booth-and-table pairs flank the aisle with counter service along the north wall."
	default:
		// The long table is a single 3.65 m group, free to move from the
		// service wall into either dining bay when the counters stack.
		x, y := grid(30, 142), grid(3, 7)
		if seed%3 == 0 {
			group("west-bar", grid(10, 48), grid(65, 112))
			group("east-bar", grid(142, 172), grid(65, 112))
		} else {
			service, seat := 0., 6.75
			if seed%3 == 2 {
				service, seat = seat, service
			}
			group("west-bar", service+grid(31, 48), grid(16, 45))
			group("east-bar", service+grid(11, 38), grid(85, 111))
			x, y = seat+grid(6, 19), grid(33, 85)
		}
		group("west", x+.1, y+.75)
		group("east", x+1.9, y+.75)
		group("bench", x, y+2)
		group("bench-north", x+1.85, y)
		group("fern", 10.2, 7.2)
		return r, summaries[2]
	}
}
