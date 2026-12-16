package rules

import "testing"

// What plans cost while others wait: the same state again, and a state not seen before with the
// memory filled.
func BenchmarkQuickAndSettle(b *testing.B) {
	for name, in := range map[string]*Input{"varied": varied(300, 2, false), "no-set": varied(300, 2, true)} {
		in.Memory = NewMemory()
		b.Run(name+"/again", func(b *testing.B) {
			for range b.N {
				Settle(in, Quick(in))
			}
		})
		b.Run(name+"/new-day", func(b *testing.B) {
			for range b.N {
				in.Memory.plans = [plansKept]kept{}
				Settle(in, Quick(in))
			}
		})
	}
}
