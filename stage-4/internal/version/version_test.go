package version

import (
	"cmp"
	"math/rand"
	"strings"
	"testing"
)

func must(t *testing.T, e Ecosystem, s string) V {
	t.Helper()
	v, err := Parse(e, s)
	if err != nil {
		t.Fatalf("Parse(%s, %q): %v", e, s, err)
	}
	return v
}

// Versions that each ecosystem accepts, from the oldest to the newest. Those on one line,
// separated by spaces, are the same version.
var ascending = map[Ecosystem][]string{
	Plain: {
		"0.0.0", "0.0.1", "0.0.10", "0.1.0", "1.0.0", "1.9.0", "1.9.11", "1.10.0", "2.0.0",
		"10.0.0", "999999999.999999999.999999999",
	},
	Wren: {
		"0.0.0-0", "0.0.0",
		"1.4.0--", // an identifier may be a hyphen
		"1.4.0-1a",
		"1.4.0-A", "1.4.0-a", "1.4.0-a.a", "1.4.0-a.0", "1.4.0-a.0.0", "1.4.0-a-", "1.4.0-ab", "1.4.0-b",
		"1.4.0-rc", "1.4.0-rc.x", "1.4.0-rc.2 1.4.0-rc.2+exp.7 1.4.0-rc.2+007", "1.4.0-rc.10",
		"1.4.0-rc.10.1", "1.4.0-rc1", "1.4.0-rc10", "1.4.0-rc2",
		"1.4.0-x-y.1+x-y", "1.4.0-0 1.4.0-0+0", "1.4.0-0.a", "1.4.0-0.0", "1.4.0-2", "1.4.0-10", "1.4.0-999999999",
		"1.4.0 1.4.0+exp.7 1.4.0+a-b 1.4.0+00 1.4.0+1234567890 1.4.0+-",
		"1.4.1-a", "1.4.1", "1.10.0-a", "1.10.0",
	},
	Heron: {
		"0", "0.0.0.0.1", "0.1", "1.4.2",
		"2.0.dev0 2.dev0 2.0.0.0.0.dev0", "2.0.dev1", "2.0.dev10", "2.0a0", "2.0a1 2a1 2.0.0a1 0!2.0a1", "2.0a10", "2.0b0", "2.0b2",
		"2.0rc0", "2.0rc1", "2.0rc9", "2.0rc10", "2.0 2 2.0.0 0!2.0 2.0.0.0.0", "2.0.post0", "2.0.post3 2.post3 2.0.0.post3",
		"2.0.0.0.1.dev0", "2.0.0.0.1", "2.0.1", "2.1.dev0", "2.1", "2.9", "2.10", "999999999",
		"1!0.0.dev0", "1!0.3", "1!0.10", "2!0", "10!0",
	},
	Crane: {
		"0~", "0-0~", "0 00 0:0 0-0 0-00", "0a", "0.9~rc1", "0.9",
		"1~~", "1~~a", "1~", "1~a", "1", "1a", "1. 1.0",
		"1.2~", "1.2~rc1-1", "1.2~rc1-2", "1.2~rc2", "1.2-~1", "1.2 1.2-0 01.2 1.02-00 0:1.2",
		"1.2-0a", "1.2-0.1", "1.2-1~", "1.2-1", "1.2-1a 1.2-1a0 1.2-01a00", "1.2-3", "1.2-10",
		"1.2-a", "1.2-.", "1.2-+",
		"1.2Z", "1.2a~", "1.2a 1.2a0 1.2a-0", "1.2a1", "1.2aa", "1.2a.", "1.2a+", "1.2b",
		"1.2. 1.2.0", "1.2.1", "1.2.a", "1.2+ 1.2+0", "1.2+1", "1.2+a",
		"1.10", "1.10+dfsg.1", "1.10+dfsg.2", "2", "999999999",
		"1:0", "2:0.9~rc1-1", "2:0.9", "10:0",
	},
}

func TestVersionsCompareInTheirEcosystemsOrder(t *testing.T) {
	for e, lines := range ascending {
		for i, a := range lines {
			for j, b := range lines {
				for _, x := range strings.Fields(a) {
					for _, y := range strings.Fields(b) {
						v, w := must(t, e, x), must(t, e, y)
						if got := sign(v.Compare(w)); got != cmp.Compare(i, j) {
							t.Errorf("%s: %s compared with %s = %d, want %d", e, x, y, got, cmp.Compare(i, j))
						}
						if (v.Key() == w.Key()) != (i == j) {
							t.Errorf("%s: keys of %s and %s", e, x, y)
						}
					}
				}
			}
		}
	}
}

func sign(n int) int { return cmp.Compare(n, 0) }

func TestAVersionKeepsItsText(t *testing.T) {
	for e, lines := range ascending {
		for _, s := range strings.Fields(strings.Join(lines, " ")) {
			if got := must(t, e, s).String(); got != s {
				t.Errorf("%s: Parse(%q).String() = %q", e, s, got)
			}
		}
	}
}

func TestParseRefusesWhatIsNotAVersion(t *testing.T) {
	refused := map[Ecosystem][]string{
		Plain: {
			".", "..", "1", "1.2", "1.2.", ".1.2", "1..2", "1.2.3.4", "1.2.3.", "01.2.3", "1.02.3", "1.2.03",
			"00.0.0", "1000000000.0.0", "0.0.1000000000", "v1.2.3", "1.2.3-rc1", "1.2.3+b", "-1.2.3", "+1.2.3",
			"1.2.x", "1,2,3", "1e1.0.0", "0x1.0.0", "1_0.0.0", "0!1.2.3", "0:1.2.3",
		},
		Wren: {
			"1", "1.2", "1.2.3.4", "01.2.3", "1.2.03", "1000000000.0.0", "v1.2.3", "1.2.3-", "1.2.3+", "1.2.3-+b",
			"1.2.3-a+", "1.2.3-a..b", "1.2.3-.a", "1.2.3-a.", "1.2.3+a..b", "1.2.3+a.", "1.2.3+.a", "1.2.3-01",
			"1.2.3-a.00", "1.2.3-1000000000", "1.2.3-a_b", "1.2.3-a~b", "1.2.3+a+b", "1.2.3+a_b", "1.2.3-é", "1.2-a.3",
			"1.2.3a", "0:1.2.3",
		},
		Heron: {
			".", "1.", ".1", "1..2", "1.2.3.4.5.6", "01", "1.02", "1000000000", "1.1000000000", "!1", "1!", "1!!2", "1!2!3",
			"01!2", "1000000000!1", "v1", "1.0a", "1.0rc", "1.0.post", "1.0.dev", "1.0a01", "1.0.post01", "1.0.dev1000000000",
			"1.0c1", "1.0.a1", "1.0.rc1", "1.0post1", "1.0dev1", "1.0-1", "1.0a1.post1", "1.0.post1.dev2", "1.0rc1a1", "1.0A1",
			"1.0RC1", "1.0.POST1", "1.0+local", "a1", "1!a1", "1.0a-1", "1.0a1.", "1.0 a1", "1:1.0", "1.0alpha1", "1.x",
		},
		Crane: {
			"a", ".1", "~1", "+1", "-1", "1-", "1--1", "1-1-1", "1-a-", ":1", "1:", "1:2:3", "1:1:1", "01:1", "a:1",
			"1000000000:1", "1000000000", "0000000001", "1.0000000001", "1-1000000000", "1:a", "1_2", "1!2", "1.2-é", "1.2é",
			"1:-1", "1-1:1", "1/2",
		},
	}
	everywhere := []string{"", " ", "\x00", "١.٢.٣"}
	for e, lines := range ascending {
		texts := append(append([]string{}, refused[e]...), everywhere...)
		good := strings.Fields(lines[len(lines)-1])[0]
		texts = append(texts, " "+good, good+" ", good+"\n", good+"\x00")
		for _, s := range texts {
			if v, err := Parse(e, s); err == nil {
				t.Errorf("Parse(%s, %q) = %q, want an error", e, s, v)
			}
		}
	}
	for _, e := range []Ecosystem{"", "Plain", "other"} {
		if _, err := Parse(e, "1.2.3"); err == nil {
			t.Errorf("a version of the ecosystem %q", e)
		}
	}
}

func TestAVersionHasAtMost64Characters(t *testing.T) {
	long := map[Ecosystem]string{
		Wren:  "1.0.0+" + strings.Repeat("a", 58),
		Crane: "1" + strings.Repeat("a", 63),
	}
	for e, s := range long {
		must(t, e, s)
		if _, err := Parse(e, s+"a"); err == nil {
			t.Errorf("%s: %d characters accepted", e, len(s)+1)
		}
	}
}

func TestParseEcosystem(t *testing.T) {
	for _, s := range []string{"plain", "wren", "heron", "crane"} {
		if e, ok := ParseEcosystem(s); !ok || string(e) != s {
			t.Errorf("%q is %q, %v", s, e, ok)
		}
	}
	for _, s := range []string{"", "Plain", "wren ", "robin"} {
		if _, ok := ParseEcosystem(s); ok {
			t.Errorf("%q is an ecosystem", s)
		}
	}
}

func TestRangeIncludesIntroducedAndExcludesFixed(t *testing.T) {
	for _, c := range []struct {
		e          Ecosystem
		low, high  string // "" is an open bound
		in, beyond string
	}{
		{Plain, "1.0.0", "1.2.0", "1.0.0 1.1.999", "0.9.9 1.2.0"},
		{Plain, "", "1.2.0", "0.0.0 1.1.0", "1.2.0"},
		{Plain, "1.0.0", "", "1.0.0 999999999.0.0", "0.9.0"},
		{Plain, "", "", "0.0.0", ""},
		{Wren, "1.0.0", "1.2.0+x", "1.0.0+b 1.2.0-rc.1", "1.0.0-rc.1 1.2.0"},
		{Heron, "1", "2.0", "1.0.0 2.0rc1", "1.0.dev3 2 2.0.post1"},
		{Crane, "1.2-0", "1:0", "1.2 999", "1.2~ 1:0-0"},
	} {
		var r Range
		if c.low != "" {
			v := must(t, c.e, c.low)
			r.Introduced = &v
		}
		if c.high != "" {
			v := must(t, c.e, c.high)
			r.Fixed = &v
		}
		for _, s := range strings.Fields(c.in) {
			if !r.Contains(must(t, c.e, s)) {
				t.Errorf("%s [%s, %s) does not contain %s", c.e, c.low, c.high, s)
			}
		}
		for _, s := range strings.Fields(c.beyond) {
			if r.Contains(must(t, c.e, s)) {
				t.Errorf("%s [%s, %s) contains %s", c.e, c.low, c.high, s)
			}
		}
	}
}

// The order of crane and wren is the hardest to see through a key, so it is checked on random
// texts against the rules of the specification, carried out one by one.
func TestKeysAgreeWithTheRulesReadLiterally(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	random := func(alphabet string, most int) string {
		b := make([]byte, 1+rng.Intn(most))
		for i := range b {
			b[i] = alphabet[rng.Intn(len(alphabet))]
		}
		return string(b)
	}
	for _, c := range []struct {
		e       Ecosystem
		make    func() string
		compare func(a, b string) int
	}{
		{Crane, func() string { return "1" + random("01aB.+~", 5) + "-" + random("01a~.", 3) }, literalCrane},
		{Wren, func() string { return "1.0.0-" + random("01aB-.", 6) }, literalWren},
	} {
		compared, same := 0, 0
		for range 100_000 {
			a, b := c.make(), c.make()
			v, errA := Parse(c.e, a)
			w, errB := Parse(c.e, b)
			if errA != nil || errB != nil {
				continue
			}
			compared++
			want := c.compare(a, b)
			if want == 0 {
				same++
			}
			if got := sign(v.Compare(w)); got != want {
				t.Fatalf("%s: %s compared with %s = %d, want %d", c.e, a, b, got, want)
			}
		}
		if compared < 20_000 || same < 20 {
			t.Errorf("%s: only %d pairs compared, %d the same", c.e, compared, same)
		}
	}
}

func literalCrane(a, b string) int {
	upA, revA, _ := strings.Cut(a, "-")
	upB, revB, _ := strings.Cut(b, "-")
	return cmp.Or(literalCranePart(upA, upB), literalCranePart(revA, revB))
}

func literalCranePart(a, b string) int {
	run := func(s *string, digit bool) string {
		i := 0
		for i < len(*s) && isDigit((*s)[i]) == digit {
			i++
		}
		r := (*s)[:i]
		*s = (*s)[i:]
		return r
	}
	rank := func(run string, i int) int {
		switch {
		case i >= len(run):
			return 1
		case run[i] == '~':
			return 0
		case run[i] == '.':
			return 1000
		case run[i] == '+':
			return 1001
		}
		return int(run[i])
	}
	value := func(run string) (n int) {
		for _, c := range run {
			n = n*10 + int(c-'0')
		}
		return n
	}
	for a != "" || b != "" {
		textA, textB := run(&a, false), run(&b, false)
		for i := 0; i < len(textA) || i < len(textB); i++ {
			if c := cmp.Compare(rank(textA, i), rank(textB, i)); c != 0 {
				return c
			}
		}
		if c := cmp.Compare(value(run(&a, true)), value(run(&b, true))); c != 0 {
			return c
		}
	}
	return 0
}

func literalWren(a, b string) int {
	_, a, _ = strings.Cut(a, "-")
	_, b, _ = strings.Cut(b, "-")
	idsA, idsB := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(idsA) && i < len(idsB); i++ {
		n, numericA := number(idsA[i])
		m, numericB := number(idsB[i])
		c := 0
		switch {
		case numericA && numericB:
			c = cmp.Compare(n, m)
		case numericA:
			c = 1
		case numericB:
			c = -1
		default:
			c = strings.Compare(idsA[i], idsB[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(idsA), len(idsB))
}

func BenchmarkParse(b *testing.B) {
	for e, s := range map[Ecosystem]string{
		Plain: "999999999.999999999.999999999",
		Wren:  "1.4.0-rc.2" + strings.Repeat(".a1", 18),
		Heron: "1!999999999.999999999.999999999.999999999.999999999rc999999999",
		Crane: "1:" + strings.Repeat("1a", 30),
	} {
		b.Run(string(e), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Parse(e, s)
			}
		})
	}
}
