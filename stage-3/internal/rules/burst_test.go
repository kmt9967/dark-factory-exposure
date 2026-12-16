package rules

import "testing"

// What plans cost while others wait, with the memory the first of them has filled.
func BenchmarkQuickAndSettle(b *testing.B) {
	for name, in := range map[string]*Input{"varied": varied(300, 2, false), "no-set": varied(300, 2, true)} {
		in.Memory = NewMemory()
		b.Run(name, func(b *testing.B) {
			for range b.N {
				Settle(in, Quick(in))
			}
		})
	}
}
