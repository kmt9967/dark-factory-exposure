package rules

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"
)

// Memory is what earlier plans found out about deployments, so that the next one need not find
// it out again. It never changes a plan: all that is kept follows from what a deployment runs,
// which is part of the name it is kept under, and from the packages, whose change empties it.
// It holds nothing of an Input's slices. The zero value is ready. Only one plan at a time may use
// it.
type Memory struct {
	revisions []uint64            // of the packages that the rest follows from
	choices   map[string][]uint64 // by signature, see choicesOf
	answers   map[string]*answer  // by signature, package and wanted releases
	size      int                 // about how many bytes the two maps take

	plans  [plansKept]kept // the last plans of Quick, the oldest overwritten first
	next   int
	buffer []byte // for planKey
}

// memoryBytes is what a Memory may grow to before it starts again.
const memoryBytes = 48 << 20

// plansKept is how many of Quick's plans are kept: the days of a week differ, little else does
// between plans that wait for one another.
const plansKept = 8

type kept struct {
	key  [sha256.Size]byte
	plan []Upgrade // nil for none kept; an empty plan is kept as a slice that is not nil
}

// answer is what a deployment can do about one package, whatever slots are left.
type answer struct {
	single  int       // the release one upgrade moves to, or -1
	known   bool      // set has been looked for
	set     []Upgrade // otherwise the set that was found, or nil
	bounded bool      // least has been worked out
	least   int       // how many packages that take a slot each any set moves at least; -1: no set
}

// proof is a plan of Quick, which needs no second proof of rule 4.
type proof struct {
	m     *model
	day   int64
	slots int
	plan  []Upgrade
}

// NewMemory returns an empty Memory.
func NewMemory() *Memory { return &Memory{} }

// sync empties the memory when a package is not what it was.
func (mem *Memory) sync(in *Input) {
	same := len(mem.revisions) == len(in.Packages)
	for i := 0; same && i < len(in.Packages); i++ {
		same = mem.revisions[i] == in.Packages[i].Revision
	}
	if same {
		return
	}
	mem.choices, mem.answers, mem.size, mem.plans, mem.next = nil, nil, 0, [plansKept]kept{}, 0
	mem.revisions = slices.Grow(mem.revisions[:0], len(in.Packages))
	for i := range in.Packages {
		mem.revisions = append(mem.revisions, in.Packages[i].Revision)
	}
}

// grow makes place for another entry of about that many bytes.
func (mem *Memory) grow(bytes int) {
	if mem.size+bytes > memoryBytes {
		mem.choices, mem.answers, mem.size = nil, nil, 0
	}
	mem.size += bytes
}

// planKey stands for everything in the Input that Quick's plan follows from, apart from the
// packages: a change to those empties the memory. It is compared by a strong hash.
func (mem *Memory) planKey(in *Input) [sha256.Size]byte {
	b := binary.AppendUvarint(mem.buffer[:0], uint64(max(in.Slots, 0)))
	for i := range in.Deployments {
		d := &in.Deployments[i]
		if !d.OpenOn(in.Day) {
			b = append(b, 0)
			continue
		}
		b = append(b, 1)
		b = binary.AppendUvarint(b, uint64(d.Criticality))
		b = binary.AppendUvarint(b, uint64(len(d.Running)))
		for j := range d.Running {
			r := &d.Running[j]
			b = binary.LittleEndian.AppendUint16(b, uint16(r.Package))
			b = binary.LittleEndian.AppendUint16(b, uint16(r.Release))
			b = binary.LittleEndian.AppendUint16(b, uint16(len(r.Open)))
			advisories := in.Packages[r.Package].Advisories
			for _, o := range r.Open {
				// The day only tells whether an exposure is exploited and overdue by now.
				flags := byte(0)
				if a := &advisories[o.Advisory]; a.Exploited >= 0 && a.Exploited <= in.Day {
					flags = 1
				}
				if in.Day > o.FixBy {
					flags |= 2
				}
				b = append(b, byte(o.Advisory), byte(o.Advisory>>8), flags)
			}
		}
	}
	mem.buffer = b
	return sha256.Sum256(b)
}

func (mem *Memory) recall(key [sha256.Size]byte) []Upgrade {
	for i := range mem.plans {
		if mem.plans[i].plan != nil && mem.plans[i].key == key {
			return mem.plans[i].plan
		}
	}
	return nil
}

func (mem *Memory) keep(key [sha256.Size]byte, plan []Upgrade) {
	mem.plans[mem.next] = kept{key, plan}
	mem.next = (mem.next + 1) % plansKept
}
