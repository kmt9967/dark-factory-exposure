package rules

import "slices"

// Memory is what earlier plans found out about deployments, so that the next one need not find
// it out again. It never changes a plan: all that is kept follows from what a deployment runs,
// which is part of the name it is kept under, and from the packages, whose change empties it.
// The zero value is ready. Only one plan at a time may use it.
type Memory struct {
	revisions []uint64            // of the packages that the rest follows from
	choices   map[string][]uint64 // by signature, see choicesOf
	answers   map[string]*answer  // by signature, package and wanted releases
	size      int                 // about how many bytes the two maps take
	quick     proof
}

// memoryBytes is what a Memory may grow to before it starts again.
const memoryBytes = 48 << 20

// answer is what a deployment can do about one package, whatever slots are left.
type answer struct {
	single int       // the release one upgrade moves to, or -1
	known  bool      // set has been looked for
	set    []Upgrade // otherwise the set that was found, or nil
}

// proof is the last plan of Quick, which needs no second proof of rule 4.
type proof struct {
	m    *model
	plan []Upgrade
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
	mem.choices, mem.answers, mem.size, mem.quick = nil, nil, 0, proof{}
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
