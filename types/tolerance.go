package types

import (
	"fmt"
	"slices"
)

// A Tolerance accepts the survival of mutation-testing [Change]s that are
// matched.
type Tolerance struct {
	Match Matcher
	// Reason MUST explain why the matched Changes survive; e.g. why they are
	// equivalent to the original.
	Reason string
}

// A Matcher reports whether a [Change] is tolerated.
type Matcher interface {
	Matches(Change) bool
}

// A Change is a single mutation of Code, as defined by a mutation-testing
// package.
type Change interface {
	fmt.Stringer
}

// Tolerated is a Bytecoder annotated with Tolerances. It compiles identically
// to the annotated Bytecoder.
type Tolerated interface {
	BytecodeHolder
	// Tolerances returns pointers that are stable for all copies of the
	// Tolerated value, allowing for comparison.
	Tolerances() []*Tolerance
}

// Tolerate annotates bc with Tolerances. They apply to every Change of bc or
// anything nested within it, including a swap of bc with an adjacent element.
func Tolerate(bc Bytecoder, ts ...Tolerance) Tolerated {
	return tolerated{bc, slices.Clone(ts)}
}

type tolerated struct {
	bc         Bytecoder
	tolerances []Tolerance
}

func (t tolerated) Bytecode() ([]byte, error) {
	return nil, fmt.Errorf("call to %T.Bytecode()", t)
}

func (t tolerated) Bytecoders() []Bytecoder {
	return []Bytecoder{t.bc}
}

func (t tolerated) Tolerances() []*Tolerance {
	ps := make([]*Tolerance, len(t.tolerances))
	for i := range t.tolerances {
		ps[i] = &t.tolerances[i]
	}
	return ps
}

// Tolerate is equivalent to [Tolerate](o, ts...).
func (o OpCode) Tolerate(ts ...Tolerance) Tolerated {
	return Tolerate(o, ts...)
}
