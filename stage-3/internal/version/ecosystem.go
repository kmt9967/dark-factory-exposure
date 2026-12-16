package version

// Ecosystem names a family of packages that write and order their versions in one way.
type Ecosystem string

const (
	Plain Ecosystem = "plain"
	Wren  Ecosystem = "wren"
	Heron Ecosystem = "heron"
	Crane Ecosystem = "crane"
)

// ParseEcosystem reads the name of an ecosystem.
func ParseEcosystem(s string) (Ecosystem, bool) {
	switch e := Ecosystem(s); e {
	case Plain, Wren, Heron, Crane:
		return e, true
	}
	return "", false
}
